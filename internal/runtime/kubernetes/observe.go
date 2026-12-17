package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Observe returns the report of each kernel of names, from the cache. It fails with an error to
// retry until the cache is synchronized.
func (k *Kernels) Observe(ctx context.Context, names []string) ([]session.KernelReport, error) {
	if !k.rt.Synced() {
		return nil, ErrNotSynced
	}
	return k.rt.kernelReports(ctx, names)
}

func (r *Runtime) kernelReports(ctx context.Context, names []string) ([]session.KernelReport, error) {
	out := make([]session.KernelReport, 0, len(names))
	for _, name := range names {
		rep, err := r.kernelReport(ctx, name)
		if err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, nil
}

// kernelReport maps the objects of a kernel to its observed state. The Pod decides when there is
// one. Before it, the kernel is prepared when its objects exist and its PVCs are bound, and
// absent otherwise, with the reason when something is missing.
func (r *Runtime) kernelReport(ctx context.Context, name string) (session.KernelReport, error) {
	rep := session.KernelReport{Name: name, State: session.ObservedAbsent, At: r.opts.Now()}
	pods, err := r.cache.podsOf(name)
	if err != nil {
		return rep, err
	}
	if len(pods) > 0 {
		return r.podReport(ctx, rep, pods[0])
	}
	job, err := r.cache.jobOf(name)
	if err != nil {
		return rep, fmt.Errorf("read the job of the kernel %s: %w", name, err)
	}
	if job != nil {
		return jobReport(rep, job), nil
	}
	return r.preparedReport(ctx, rep)
}

// podReport maps the Pod of a kernel. Ready is running, a finished container is terminated with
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
	main := mainContainer(pod)
	switch {
	case main != nil && main.State.Terminated != nil:
		t := main.State.Terminated
		code := t.ExitCode
		rep.State, rep.ExitCode, rep.WaitReason = session.ObservedTerminated, &code, t.Message
	case pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed:
		rep.State, rep.WaitReason = session.ObservedTerminated, pod.Status.Reason
	case podReady(pod):
		rep.State = session.ObservedRunning
	default:
		rep.State, rep.WaitReason = session.ObservedPrepared, waitReason(pod)
	}
	return rep, nil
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
func (r *Runtime) preparedReport(ctx context.Context, rep session.KernelReport) (session.KernelReport, error) {
	c := r.cache
	secret, err := c.secrets.Secrets(c.ns).Get(environName(rep.Name))
	if err != nil {
		return rep, ignoreNotFound(err)
	}
	var rec prepared
	if err := json.Unmarshal([]byte(secret.Annotations[AnnotationPrepared]), &rec); err != nil {
		rep.WaitReason = "invalid_prepared_record"
		return rep, nil
	}
	if reason := r.missing(rec); reason != "" {
		rep.WaitReason = reason
		return rep, nil
	}
	for _, pvc := range rec.PVCs {
		obj, err := c.pvcs.PersistentVolumeClaims(c.ns).Get(pvc)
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
	if id, err := parseAgent(rec.AgentID); err == nil {
		rep.AgentID = &id
	}
	return rep, nil
}

// missing returns the reason of the first object the record lists that the cache does not hold.
func (r *Runtime) missing(rec prepared) string {
	c := r.cache
	if rec.PullKey != "" {
		if _, err := c.secrets.Secrets(c.ns).Get(rec.PullKey); err != nil {
			return "missing: " + rec.PullKey
		}
	}
	if rec.Claim != "" {
		if _, err := c.claims.ResourceClaims(c.ns).Get(rec.Claim); err != nil {
			return "missing: " + rec.Claim
		}
	}
	if rec.PodGroup != "" && c.groups != nil {
		if _, err := c.groups.PodGroups(c.ns).Get(rec.PodGroup); err != nil {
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
