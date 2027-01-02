package kubernetes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Observe returns the report of each kernel of names, from the cache. It fails with an error to
// retry until the cache is synchronized.
func (k *Kernels) Observe(ctx context.Context, names []string) ([]session.KernelReport, error) {
	l, err := k.rt.cache.view()
	if err != nil {
		return nil, err
	}
	return k.rt.kernelReports(ctx, l, names)
}

// ConfirmAbsent reads the Pods and the Job of each kernel from the kube API: the cache Observe
// answers from may be behind, as after the watch lost the cluster. A kernel with neither is
// absent. It stops at the first read that fails, so a cluster that does not answer is waited for
// once, and leaves out the kernels it did not read.
func (k *Kernels) ConfirmAbsent(ctx context.Context, names []string) ([]session.KernelAbsence, error) {
	out := make([]session.KernelAbsence, 0, len(names))
	for _, name := range names {
		absent, err := k.rt.holdsNoKernel(ctx, name)
		if err != nil {
			if len(out) == 0 {
				return nil, err
			}
			slog.WarnContext(ctx, "read the absent kernels", "namespace", k.rt.opts.Namespace,
				"environment", k.rt.opts.EnvironmentName, "unread", len(names)-len(out), "error", err)
			break
		}
		out = append(out, session.KernelAbsence{Name: name, Absent: absent})
	}
	return out, nil
}

func (r *Runtime) holdsNoKernel(ctx context.Context, name string) (bool, error) {
	ns := r.opts.Namespace
	pods, err := list[*corev1.PodList](ctx, r.limit, r.client.CoreV1().Pods(ns), LabelKernel+"="+name)
	if err != nil || len(pods.Items) > 0 {
		return false, err
	}
	_, ok, err := find(ctx, r.limit, r.client.BatchV1().Jobs(ns), name)
	return err == nil && !ok, err
}

func (r *Runtime) kernelReports(ctx context.Context, l *listers, names []string) ([]session.KernelReport, error) {
	out := make([]session.KernelReport, 0, len(names))
	for _, name := range names {
		rep, err := r.kernelReport(ctx, l, name)
		if err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, nil
}

// kernelReport is the observed state of a kernel and the GPUs its claim got.
func (r *Runtime) kernelReport(ctx context.Context, l *listers, name string) (session.KernelReport, error) {
	rep, err := r.stateReport(ctx, l, name)
	if err != nil {
		return rep, err
	}
	rep.Allocation, err = r.allocation(l, name)
	return rep, err
}

// allocation reads the GPUs the claim of the kernel got, nil without a claim or before it is
// allocated.
func (r *Runtime) allocation(l *listers, name string) (*session.KernelAllocation, error) {
	claim, err := l.claims.ResourceClaims(r.cache.ns).Get(claimName(name))
	if err != nil {
		if err := ignoreNotFound(err); err != nil {
			return nil, fmt.Errorf("read the claim of the kernel %s: %w", name, err)
		}
		return nil, nil
	}
	if claim.Status.Allocation == nil {
		return nil, nil
	}
	return &session.KernelAllocation{Devices: r.claimDevices(claim)}, nil
}

// claimDevices are the devices of GPUDriver an allocated claim got.
func (r *Runtime) claimDevices(claim *resourcev1.ResourceClaim) []session.AllocatedDevice {
	var out []session.AllocatedDevice
	memoryDomain, memoryName := r.opts.qualify(r.opts.GPUMemoryCapacity)
	for _, res := range claim.Status.Allocation.Devices.Results {
		if res.Driver != r.opts.GPUDriver {
			continue
		}
		d := session.AllocatedDevice{Driver: res.Driver, Pool: res.Pool, Name: res.Device}
		for name, q := range res.ConsumedCapacity {
			if domain, short := r.opts.qualify(string(name)); domain == memoryDomain && short == memoryName {
				bytes := q.Value()
				d.SharedMemory = &bytes
			}
		}
		out = append(out, d)
	}
	return out
}

// stateReport maps the objects of a kernel to its observed state. The Pod decides when there is
// one. Before it, the kernel is prepared when its objects exist and its PVCs are bound, and
// absent otherwise, with the reason when something is missing.
func (r *Runtime) stateReport(ctx context.Context, l *listers, name string) (session.KernelReport, error) {
	rep := session.KernelReport{Name: name, State: session.ObservedAbsent, At: r.opts.Now()}
	pods, err := l.podsOf(r.cache.ns, name)
	if err != nil {
		return rep, err
	}
	if len(pods) > 0 {
		return r.podReport(ctx, rep, pods[0])
	}
	job, err := l.jobOf(r.cache.ns, name)
	if err != nil {
		return rep, fmt.Errorf("read the job of the kernel %s: %w", name, err)
	}
	if job != nil {
		return jobReport(rep, job), nil
	}
	return r.preparedReport(l, rep)
}

// ObserveHealth returns the health of each kernel of names whose Pod has the readiness probe of
// an application: healthy while the Pod is Ready. It reads the cache as Observe does.
func (k *Kernels) ObserveHealth(_ context.Context, names []string) ([]session.KernelHealthReport, error) {
	l, err := k.rt.cache.view()
	if err != nil {
		return nil, err
	}
	var out []session.KernelHealthReport
	for _, name := range names {
		pods, err := l.podsOf(k.rt.cache.ns, name)
		if err != nil {
			return nil, err
		}
		if len(pods) == 0 || !healthChecked(pods[0]) {
			continue
		}
		health := session.KernelUnhealthy
		if podReady(pods[0]) {
			health = session.KernelHealthy
		}
		out = append(out, session.KernelHealthReport{Name: name, Health: health, At: k.rt.opts.Now()})
	}
	return out, nil
}

// healthChecked reports whether the readiness probe of the Pod is the one of an application.
func healthChecked(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Spec.Containers, func(c corev1.Container) bool {
		return c.Name == containerName && c.ReadinessProbe != nil && c.ReadinessProbe.HTTPGet != nil
	})
}

// running reports whether the Pod of a kernel is up. Ready says so, but with a health check Ready
// is the health of the application: there the container runs and passed its startup probe.
func running(pod *corev1.Pod, main *corev1.ContainerStatus) bool {
	if !healthChecked(pod) {
		return podReady(pod)
	}
	return main != nil && main.State.Running != nil && main.Started != nil && *main.Started
}

// podReport maps the Pod of a kernel. A Pod that is up is running, a finished container is terminated with
// its exit code, and a Pod that is neither waits with the reason kubelet or the scheduler gave.
func (r *Runtime) podReport(ctx context.Context, rep session.KernelReport, pod *corev1.Pod) (session.KernelReport, error) {
	if pod.Spec.NodeName != "" && r.opts.Directory != nil {
		id, ok, err := r.opts.Directory.AgentID(ctx, pod.Spec.NodeName)
		if err != nil {
			return rep, fmt.Errorf("find the agent of the node %s: %w", pod.Spec.NodeName, err)
		}
		if ok {
			rep.AgentID = &id
		}
	}
	return stateOfPod(rep, pod), nil
}

// stateOfPod is the part of the report of a Pod that the Pod alone decides.
func stateOfPod(rep session.KernelReport, pod *corev1.Pod) session.KernelReport {
	main := mainContainer(pod)
	switch {
	case main != nil && main.State.Terminated != nil:
		t := main.State.Terminated
		code := t.ExitCode
		rep.State, rep.ExitCode, rep.WaitReason = session.ObservedTerminated, &code, terminationReason(t)
	case pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed:
		rep.State, rep.WaitReason = session.ObservedTerminated, cmp.Or(pod.Status.Reason, waitReason(pod))
	case running(pod, main):
		rep.State = session.ObservedRunning
	default:
		rep.State, rep.WaitReason = session.ObservedPrepared, waitReason(pod)
	}
	return rep
}

// maxWaitReason is the longest reason a report carries.
const maxWaitReason = 512

// terminationReason is the reason of a finished container. A normal completion has the reason
// only. Another end has the message the entrypoint wrote too (a start refusal names the target
// path and kind). It is cut to maxWaitReason bytes.
func terminationReason(t *corev1.ContainerStateTerminated) string {
	reason := t.Reason
	if t.ExitCode != 0 && t.Message != "" {
		reason = strings.TrimPrefix(reason+": "+t.Message, ": ")
	}
	if len(reason) > maxWaitReason {
		reason = strings.ToValidUTF8(reason[:maxWaitReason], "")
	}
	return reason
}

func jobReport(rep session.KernelReport, job *batchv1.Job) session.KernelReport {
	rep.State = session.ObservedPrepared
	for _, c := range job.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case batchv1.JobComplete:
			zero := int32(0)
			rep.State, rep.ExitCode = session.ObservedTerminated, &zero
		case batchv1.JobFailed:
			rep.State, rep.WaitReason = session.ObservedTerminated, c.Reason
		case batchv1.JobSuspended, batchv1.JobFailureTarget, batchv1.JobSuccessCriteriaMet, batchv1.JobSchedulingBlocked:
		}
	}
	return rep
}

func mainContainer(pod *corev1.Pod) *corev1.ContainerStatus {
	for i := range pod.Status.ContainerStatuses {
		if pod.Status.ContainerStatuses[i].Name == containerName {
			return &pod.Status.ContainerStatuses[i]
		}
	}
	return nil
}

func podReady(pod *corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// waitReason is why a Pod is not running: the waiting reason of a container (ErrImagePull,
// ImagePullBackOff, CreateContainerConfigError), the failed init container, or Unschedulable.
func waitReason(pod *corev1.Pod) string {
	for _, s := range pod.Status.InitContainerStatuses {
		if w := s.State.Waiting; w != nil && w.Reason != "" && w.Reason != "PodInitializing" {
			return w.Reason
		}
		if t := s.State.Terminated; t != nil && t.ExitCode != 0 {
			return "Init:" + t.Reason
		}
	}
	for _, s := range pod.Status.ContainerStatuses {
		if w := s.State.Waiting; w != nil && w.Reason != "" && w.Reason != "ContainerCreating" {
			return w.Reason
		}
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason != "" {
			return c.Reason
		}
	}
	return ""
}

// preparedReport answers for a kernel with no Pod: it is prepared when its environ Secret and
// the objects the Secret records exist and every PVC is Bound.
func (r *Runtime) preparedReport(l *listers, rep session.KernelReport) (session.KernelReport, error) {
	ns := r.cache.ns
	secret, err := l.secrets.Namespace(ns).Get(environName(rep.Name))
	if err != nil {
		return rep, ignoreNotFound(err)
	}
	if secret.Annotations[AnnotationCreated] != "" {
		// CreateKernel asked for the Pod or Job and neither is there: it ended and was deleted, or
		// the cache has not seen it yet. Either way the kernel is not prepared any more.
		return rep, nil
	}
	var rec prepared
	if err := json.Unmarshal([]byte(secret.Annotations[AnnotationPrepared]), &rec); err != nil {
		rep.WaitReason = "invalid_prepared_record"
		return rep, nil
	}
	if reason := r.missing(l, rec); reason != "" {
		rep.WaitReason = reason
		return rep, nil
	}
	for _, pvc := range rec.PVCs {
		obj, err := l.pvcs.PersistentVolumeClaims(ns).Get(pvc)
		switch {
		case err != nil && ignoreNotFound(err) != nil:
			return rep, fmt.Errorf("read the PVC %s: %w", pvc, err)
		case err != nil:
			rep.WaitReason = "volume_unavailable: " + pvc + " not found"
			return rep, nil
		case obj.Status.Phase != corev1.ClaimBound:
			rep.WaitReason = "volume_unavailable: " + pvc + " " + string(obj.Status.Phase)
			return rep, nil
		}
	}
	rep.State = session.ObservedPrepared
	if id, err := parseAgent(secret.Annotations[AnnotationAgent]); err == nil {
		rep.AgentID = &id
	}
	return rep, nil
}

// missing returns the reason of the first object the record lists that the cache does not hold.
func (r *Runtime) missing(l *listers, rec prepared) string {
	ns := r.cache.ns
	if rec.PullKey != "" {
		if _, err := l.secrets.Namespace(ns).Get(rec.PullKey); err != nil {
			return "missing: " + rec.PullKey
		}
	}
	if rec.Claim != "" {
		if _, err := l.claims.ResourceClaims(ns).Get(rec.Claim); err != nil {
			return "missing: " + rec.Claim
		}
	}
	if rec.PodGroup != "" && l.groups != nil {
		if _, err := l.groups.PodGroups(ns).Get(rec.PodGroup); err != nil {
			return "missing: " + rec.PodGroup
		}
	}
	return ""
}

func parseAgent(s string) (entity.AgentID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return entity.AgentID{}, err
	}
	return entity.NewID[entity.AgentKind](u), nil
}
