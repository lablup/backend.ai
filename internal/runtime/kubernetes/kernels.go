package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// Kernels is the runtime of the session Machine. Get it from Runtime.Kernels.
type Kernels struct{ rt *Runtime }

// prepared is what the environ Secret of a kernel records: the objects the kernel needs.
type prepared struct {
	Session  string   `json:"session"`
	PullKey  string   `json:"pull_secret,omitempty"`
	Claim    string   `json:"claim,omitempty"`
	PodGroup string   `json:"pod_group,omitempty"`
	PVCs     []string `json:"pvcs,omitempty"`
	AgentID  string   `json:"agent,omitempty"`
}

// pullSecret returns whether the registry of the request has a credential.
func (r *Runtime) pullSecret(ctx context.Context, req session.KernelRequest) ([]byte, bool, error) {
	if r.opts.Registries == nil || req.RegistryID == nil {
		return nil, false, nil
	}
	data, ok, err := r.opts.Registries.DockerConfigJSON(ctx, *req.RegistryID)
	if err != nil {
		return nil, false, fmt.Errorf("get the credential of the registry %s: %w", req.RegistryID, err)
	}
	return data, ok, nil
}

// PrepareKernel creates the objects a kernel needs before its Pod: the pull Secret, the
// ResourceClaim, the PodGroup and the environ Secret, which comes last and records the rest.
func (k *Kernels) PrepareKernel(ctx context.Context, req session.KernelRequest) (session.Reply, error) {
	return kernelReply(k.rt.prepare(ctx, req))
}

func (r *Runtime) prepare(ctx context.Context, req session.KernelRequest) error {
	p, err := r.resolve(req)
	if err != nil {
		return err
	}
	var groups podGroups
	if p.gang {
		if groups, err = r.gangGroups(); err != nil {
			return err
		}
	}
	ns, kernel := r.opts.Namespace, req.Kernel.String()
	rec := prepared{Session: req.SessionID.String(), PVCs: p.pvcs(), AgentID: req.AgentID.String()}
	data, hasPull, err := r.pullSecret(ctx, req)
	if err != nil {
		return err
	}
	if hasPull {
		rec.PullKey = pullName(req.RegistryID.String())
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: rec.PullKey, Namespace: ns, Labels: map[string]string{
				LabelManaged: "true", LabelKind: KindPullKey, LabelRegistry: req.RegistryID.String(),
			}},
			Type: corev1.SecretTypeDockerConfigJson,
			Data: map[string][]byte{corev1.DockerConfigJsonKey: data},
		}
		secret, err = stamp(secret)
		if err != nil {
			return err
		}
		if err := upsert(ctx, r.limit, r.client.CoreV1().Secrets(ns), secret); err != nil {
			return err
		}
	}
	if len(p.devices) > 0 {
		rec.Claim = claimName(kernel)
		claim, err := r.claim(req, p)
		if err != nil {
			return err
		}
		if err := ensure(ctx, r.limit, r.client.ResourceV1().ResourceClaims(ns), claim); err != nil {
			return err
		}
	}
	if p.gang {
		rec.PodGroup = req.SessionID.String()
		if err := groups.ensureGroup(ctx, r.podGroup(req)); err != nil {
			return err
		}
		// The label goes on after the hash of the group was taken, so the session of a kernel
		// is found from the group when no other object of the kernel is left.
		if err := groups.labelGroup(ctx, ns, rec.PodGroup, kernel); err != nil {
			return err
		}
	}
	env, err := r.environ(req, rec)
	if err != nil {
		return err
	}
	return ensure(ctx, r.limit, r.client.CoreV1().Secrets(ns), env)
}

func (r *Runtime) claim(req session.KernelRequest, p plan) (*resourcev1.ResourceClaim, error) {
	var reqs []resourcev1.DeviceRequest
	for _, d := range p.devices {
		reqs = append(reqs, resourcev1.DeviceRequest{
			Name: sanitize(d.slot),
			Exactly: &resourcev1.ExactDeviceRequest{
				DeviceClassName: d.class, AllocationMode: resourcev1.DeviceAllocationModeExactCount, Count: d.count,
			},
		})
	}
	claim := &resourcev1.ResourceClaim{
		ObjectMeta: metav1.ObjectMeta{Name: claimName(req.Kernel.String()), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindClaim)},
		Spec:       resourcev1.ResourceClaimSpec{Devices: resourcev1.DeviceClaim{Requests: reqs}},
	}
	return stamp(claim)
}

// gangGroups returns the PodGroup API of a session of several kernels, or the rejection of a
// cluster that serves none.
func (r *Runtime) gangGroups() (podGroups, error) {
	groups, err := r.cache.podGroups()
	if err != nil {
		return nil, classify(err)
	}
	if groups == nil {
		return nil, rejected(CodeNoPodGroupAPI, "the cluster has no PodGroup API, so it runs only a session of one kernel")
	}
	return groups, nil
}

func (r *Runtime) podGroup(req session.KernelRequest) podGroupSpec {
	id := req.SessionID.String()
	return podGroupSpec{
		name: id, ns: r.opts.Namespace, minCount: req.ClusterSize,
		labels: map[string]string{LabelManaged: "true", LabelKind: KindPodGroup, LabelSession: id},
	}
}

func (r *Runtime) environ(req session.KernelRequest, rec prepared) (*corev1.Secret, error) {
	body, err := json.Marshal(rec)
	if err != nil {
		return nil, fmt.Errorf("encode the prepared objects: %w", err)
	}
	data := make(map[string][]byte, len(req.Environ)+1)
	for k, v := range req.Environ {
		data[k] = []byte(v)
	}
	if req.BootstrapScript != nil {
		data[bootstrapKey] = []byte(*req.BootstrapScript)
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: environName(req.Kernel.String()), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindEnviron),
			Annotations: map[string]string{AnnotationPrepared: string(body)},
		},
		Data: data,
	}
	return stamp(secret)
}

// CreateKernel creates the Pod of an interactive kernel or the Job of a batch kernel, which
// refers to the objects PrepareKernel created.
func (k *Kernels) CreateKernel(ctx context.Context, req session.KernelRequest) (session.Reply, error) {
	return kernelReply(k.rt.create(ctx, req))
}

func (r *Runtime) create(ctx context.Context, req session.KernelRequest) error {
	p, err := r.resolve(req)
	if err != nil {
		return err
	}
	_, hasPull, err := r.pullSecret(ctx, req)
	if err != nil {
		return err
	}
	ns := r.opts.Namespace
	if isBatch(req) {
		job, err := r.job(ctx, req, p, hasPull)
		if err != nil {
			return err
		}
		if err := r.markCreated(ctx, req.Kernel.String()); err != nil {
			return err
		}
		return ensure(ctx, r.limit, r.client.BatchV1().Jobs(ns), job)
	}
	pod, err := r.pod(ctx, req, p, hasPull)
	if err != nil {
		return err
	}
	if err := r.markCreated(ctx, req.Kernel.String()); err != nil {
		return err
	}
	return ensure(ctx, r.limit, r.client.CoreV1().Pods(ns), pod)
}

// markCreated records on the environ Secret that the Pod or Job of the kernel is being asked
// for, before it is. From then on a kernel with no Pod and no Job is gone, not prepared.
func (r *Runtime) markCreated(ctx context.Context, kernel string) error {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	patch := []byte(`{"metadata":{"annotations":{"` + AnnotationCreated + `":"true"}}}`)
	_, err = r.client.CoreV1().Secrets(r.opts.Namespace).Patch(ctx, environName(kernel), types.MergePatchType, patch, metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return rejected(CodeNotFound, "the environ secret of the kernel "+kernel+" is not there; prepare it first")
	}
	if err != nil {
		return classify(err)
	}
	return nil
}

// TerminateKernel deletes the Pod or the Job, the ResourceClaim and the PodGroup of the session
// of the kernel, and the environ Secret last, so that a repeated request still finds the
// session. An object that is absent is success. A Pod that outlived its grace period is
// deleted with a grace period of zero.
func (k *Kernels) TerminateKernel(ctx context.Context, name string) error {
	r := k.rt
	ns := r.opts.Namespace
	pods, err := list[*corev1.PodList](ctx, r.limit, r.client.CoreV1().Pods(ns), LabelKernel+"="+name)
	if err != nil {
		return err
	}
	sessionID, err := r.sessionOf(ctx, name, pods)
	if err != nil {
		return err
	}
	if err := r.deletePods(ctx, pods); err != nil {
		return err
	}
	background := metav1.DeletePropagationBackground
	if err := remove(ctx, r.limit, drop(r.client.BatchV1().Jobs(ns), name).with(metav1.DeleteOptions{PropagationPolicy: &background})); err != nil {
		return err
	}
	if err := remove(ctx, r.limit, drop(r.client.ResourceV1().ResourceClaims(ns), claimName(name))); err != nil {
		return err
	}
	if sessionID != "" {
		groups, err := r.cache.podGroups()
		if err != nil {
			return classify(err)
		}
		if groups != nil {
			if err := groups.removeGroup(ctx, ns, sessionID); err != nil {
				return err
			}
		}
	}
	return remove(ctx, r.limit, drop(r.client.CoreV1().Secrets(ns), environName(name)))
}

// sessionOf finds the session of a kernel: from its environ Secret, else from the session label
// of what remains of it (a Pod, a ResourceClaim, a Job), so that the cleanup of a preparation
// that failed before the Secret still reaches the PodGroup. It is empty when nothing is left.
func (r *Runtime) sessionOf(ctx context.Context, name string, pods *corev1.PodList) (string, error) {
	ns := r.opts.Namespace
	env, ok, err := find[*corev1.Secret](ctx, r.limit, r.client.CoreV1().Secrets(ns), environName(name))
	if err != nil {
		return "", err
	}
	if ok {
		var rec prepared
		if json.Unmarshal([]byte(env.Annotations[AnnotationPrepared]), &rec) == nil && rec.Session != "" {
			return rec.Session, nil
		}
	}
	for _, p := range pods.Items {
		if id := p.Labels[LabelSession]; id != "" {
			return id, nil
		}
	}
	claim, ok, err := find[*resourcev1.ResourceClaim](ctx, r.limit, r.client.ResourceV1().ResourceClaims(ns), claimName(name))
	if err != nil {
		return "", err
	}
	if ok && claim.Labels[LabelSession] != "" {
		return claim.Labels[LabelSession], nil
	}
	job, ok, err := find[*batchv1.Job](ctx, r.limit, r.client.BatchV1().Jobs(ns), name)
	if err != nil {
		return "", err
	}
	if ok && job.Labels[LabelSession] != "" {
		return job.Labels[LabelSession], nil
	}
	groups, err := r.cache.podGroups()
	if err != nil {
		return "", classify(err)
	}
	if groups == nil {
		return "", nil
	}
	return groups.groupOf(ctx, ns, LabelKernelPrefix+name)
}

// deletePods deletes the Pods of the kernel: the Pod named by it and the Pod of its Job.
func (r *Runtime) deletePods(ctx context.Context, pods *corev1.PodList) error {
	ns := r.opts.Namespace
	for _, pod := range pods.Items {
		var opts metav1.DeleteOptions
		if t := pod.DeletionTimestamp; t != nil && !r.opts.Now().Before(t.Time) {
			zero := int64(0)
			opts.GracePeriodSeconds = &zero
		}
		if err := remove(ctx, r.limit, drop(r.client.CoreV1().Pods(ns), pod.Name).with(opts)); err != nil {
			return err
		}
	}
	return nil
}

// sanitize makes a slot name a DNS label.
func sanitize(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c == '.' || c == '_' {
			out[i] = '-'
		}
	}
	return string(out)
}
