package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	schedulingv1beta1 "k8s.io/api/scheduling/v1beta1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/entity"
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
}

// pullSecret returns whether the registry of the request has a credential.
func (r *Runtime) pullSecret(ctx context.Context, req session.KernelRequest) ([]byte, bool, error) {
	return r.registryAuth(ctx, req.RegistryID)
}

// registryAuth returns the data of the pull Secret of the registry, and false for a registry with
// no credential.
func (r *Runtime) registryAuth(ctx context.Context, registry *entity.ContainerRegistryID) ([]byte, bool, error) {
	if r.opts.Registries == nil || registry == nil {
		return nil, false, nil
	}
	l, ok, err := r.opts.Registries.Login(ctx, *registry)
	if err != nil {
		return nil, false, fmt.Errorf("get the credential of the registry %s: %w", registry, err)
	}
	if !ok {
		return nil, false, nil
	}
	data, err := dockerConfigJSON(l)
	if err != nil {
		return nil, false, fmt.Errorf("the credential of the registry %s: %w", registry, err)
	}
	return data, true, nil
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
	if err := r.checkImageCommand(req); err != nil {
		return err
	}
	ns, kernel := r.opts.Namespace, req.Kernel.String()
	rec := prepared{Session: req.SessionID.String(), PVCs: p.pvcs()}
	data, hasPull, err := r.pullSecret(ctx, req)
	if err != nil {
		return err
	}
	if hasPull {
		rec.PullKey = pullName(req.RegistryID.String())
		secret, err := pullSecretObject(ns, req.RegistryID.String(), data)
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
		if err := r.ensureClaim(ctx, claim); err != nil {
			return err
		}
	}
	if p.gang {
		rec.PodGroup = req.SessionID.String()
		group, err := r.podGroup(req)
		if err != nil {
			return err
		}
		if err := ensure(ctx, r.limit, r.client.SchedulingV1beta1().PodGroups(ns), group); err != nil {
			return err
		}
		if err := r.labelGroup(ctx, group.Name, kernel); err != nil {
			return err
		}
	}
	env, err := r.environ(req, rec)
	if err != nil {
		return err
	}
	return r.ensureEnviron(ctx, env)
}

// checkImageCommand refuses a replica that has nothing to run: it has no startup command, and no
// command of its image to give the kernel entrypoint.
func (r *Runtime) checkImageCommand(req session.KernelRequest) error {
	if r.opts.EntrypointImage == "" || req.SessionType != session.KindInference || !req.RunsImageCommand ||
		hasStartupCommand(req) || len(req.ImageCommand) > 0 {
		return nil
	}
	return noImageCommand(req.ImageCommand)
}

// noImageCommand is the rejection of a replica with no command of its image. A nil command is one
// that is not saved, an empty one that of an image that has none.
func noImageCommand(command []string) error {
	if command == nil {
		return rejected(CodeNoImageCommand, "the ENTRYPOINT and CMD of the image are not saved: scan the image again, or give a startup command")
	}
	return rejected(CodeNoImageCommand, "the image has no ENTRYPOINT and no CMD: give a startup command")
}

// ensureClaim creates the ResourceClaim of a kernel. A claim that exists with another spec, as
// when the memory of the device of the agent changed, is replaced while no device is allocated
// to it. An allocated claim is never replaced: it is a spec conflict.
func (r *Runtime) ensureClaim(ctx context.Context, claim *resourcev1.ResourceClaim) error {
	c := r.client.ResourceV1().ResourceClaims(r.opts.Namespace)
	cur, created, err := obtain(ctx, r.limit, c, claim)
	if err != nil || created {
		return err
	}
	if cur.DeletionTimestamp != nil {
		return errClaimDeleting(claim.Name)
	}
	if sameSpec(cur, claim) {
		return nil
	}
	if cur.Status.Allocation != nil {
		return specConflict(claim.Name)
	}
	pre := metav1.Preconditions{UID: &cur.UID, ResourceVersion: &cur.ResourceVersion}
	if err := remove(ctx, r.limit, drop(c, claim.Name).with(metav1.DeleteOptions{Preconditions: &pre})); err != nil {
		return err
	}
	cur, created, err = obtain(ctx, r.limit, c, claim)
	switch {
	case err != nil || created:
		return err
	case cur.DeletionTimestamp != nil:
		return errClaimDeleting(claim.Name)
	case sameSpec(cur, claim):
		return nil
	}
	return specConflict(claim.Name)
}

// errClaimDeleting is the error to retry for a ResourceClaim that is being deleted: the request
// succeeds when the deletion is done.
func errClaimDeleting(name string) error {
	return fmt.Errorf("the ResourceClaim %s is being deleted", name)
}

// ensureEnviron creates the environ Secret of a kernel. The prepared record (the pull Secret)
// and the agent are not part of its hash: a Secret that exists with the same hash gets them
// updated, and one with another hash is replaced until CreateKernel asked for the Pod or Job.
func (r *Runtime) ensureEnviron(ctx context.Context, env *corev1.Secret) error {
	c := r.client.CoreV1().Secrets(r.opts.Namespace)
	cur, created, err := obtain(ctx, r.limit, c, env)
	if err != nil || created {
		return err
	}
	if sameSpec(cur, env) {
		if cur.Annotations[AnnotationPrepared] == env.Annotations[AnnotationPrepared] && cur.Annotations[AnnotationAgent] == env.Annotations[AnnotationAgent] {
			return nil
		}
		var body annotationPatch
		body.Metadata.Annotations = map[string]string{
			AnnotationPrepared: env.Annotations[AnnotationPrepared], AnnotationAgent: env.Annotations[AnnotationAgent],
		}
		patch, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode the patch of the environ secret: %w", err)
		}
		return r.patchSecret(ctx, env.Name, patch)
	}
	if cur.Annotations[AnnotationCreated] != "" {
		return specConflict(env.Name)
	}
	pre := metav1.Preconditions{UID: &cur.UID, ResourceVersion: &cur.ResourceVersion}
	if err := remove(ctx, r.limit, drop(c, env.Name).with(metav1.DeleteOptions{Preconditions: &pre})); err != nil {
		return err
	}
	cur, created, err = obtain(ctx, r.limit, c, env)
	switch {
	case err != nil || created:
		return err
	case cur.DeletionTimestamp != nil:
		return fmt.Errorf("the environ secret %s is being deleted", env.Name)
	case sameSpec(cur, env):
		return nil
	}
	return specConflict(env.Name)
}

// annotationPatch is the merge patch of the annotations of an object.
type annotationPatch struct {
	Metadata struct {
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
}

func (r *Runtime) patchSecret(ctx context.Context, name string, patch []byte) error {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := r.client.CoreV1().Secrets(r.opts.Namespace).Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return classify(err)
	}
	return nil
}

// selector is the CEL expression a request selects its devices with: the devices of GPUDriver
// with the attributes of GPUDeviceAttributes, and the conditions given. A device without a
// capacity or an attribute the expression reads does not match, and is no error.
func (r *Runtime) selector(conditions ...string) string {
	all := []string{fmt.Sprintf("device.driver == %q", r.opts.GPUDriver)}
	for _, name := range slices.Sorted(maps.Keys(r.opts.GPUDeviceAttributes)) {
		d, n := r.opts.qualify(name)
		all = append(all, fmt.Sprintf("%[1]q in device.attributes && %[2]q in device.attributes[%[1]q] && device.attributes[%[1]q][%[2]q] == %[3]q",
			d, n, r.opts.GPUDeviceAttributes[name]))
	}
	return strings.Join(append(all, conditions...), " && ")
}

// shareSelector selects the devices that several claims can share. A memory share is a capacity
// request, which on any other device takes the whole device.
func (r *Runtime) shareSelector(conditions ...string) string {
	return r.selector(append([]string{"device.allowMultipleAllocations == true"}, conditions...)...)
}

// memoryCondition matches the devices whose memory is the given bytes.
func (r *Runtime) memoryCondition(bytes int64) string {
	d, n := r.opts.qualify(r.opts.GPUMemoryCapacity)
	return fmt.Sprintf("%[1]q in device.capacity && %[2]q in device.capacity[%[1]q] && device.capacity[%[1]q][%[2]q].compareTo(quantity(%[3]q)) == 0",
		d, n, strconv.FormatInt(bytes, 10))
}

// deviceConditions limits a claim to the settled GPU: its memory, and the names GPUDriver reports
// for its model, or no model name at all (no attribute, or one that is not a string or is empty, as
// the node report reads it). A model without such a name is rejected, not left unlimited. %q writes a string literal CEL reads back as the same string.
// The type is checked with `in [string]`: the cost estimate of `== string` is over the limit of the cluster.
func (r *Runtime) deviceConditions(dev session.KernelDevice) ([]string, error) {
	if dev.Model == nil {
		return []string{r.memoryCondition(dev.Memory), r.unnamedCondition()}, nil
	}
	named, ok := r.namedCondition(dev.Model.Names)
	if !ok {
		return nil, rejected(CodeBadResource, "the device model of the kernel has no model name of the driver "+r.opts.GPUDriver)
	}
	return []string{r.memoryCondition(dev.Memory), named}, nil
}

// unnamedCondition matches the devices with no model name.
func (r *Runtime) unnamedCondition() string {
	d, n := r.opts.qualify(r.opts.GPUModelAttribute)
	has := fmt.Sprintf("%[1]q in device.attributes && %[2]q in device.attributes[%[1]q]", d, n)
	named := fmt.Sprintf(`%[1]s && type(device.attributes[%[2]q][%[3]q]) in [string] && device.attributes[%[2]q][%[3]q] != ""`, has, d, n)
	return "!(" + named + ")"
}

// namedCondition matches the devices with one of the names GPUDriver reports. ok is false when
// names has none of the driver.
func (r *Runtime) namedCondition(models []session.DeviceModelName) (string, bool) {
	d, n := r.opts.qualify(r.opts.GPUModelAttribute)
	has := fmt.Sprintf("%[1]q in device.attributes && %[2]q in device.attributes[%[1]q]", d, n)
	var names []string
	for _, m := range models {
		if m.Driver == r.opts.GPUDriver {
			names = append(names, strconv.Quote(m.Name))
		}
	}
	if len(names) == 0 {
		return "", false
	}
	return fmt.Sprintf("%s && device.attributes[%q][%q] in [%s]", has, d, n, strings.Join(names, ", ")), true
}

// claim makes the ResourceClaim of the devices of a kernel. With KernelRequest.Device every
// request selects only that GPU, and its memory is the memory of a whole device. A share asks for its memory of a
// device that several claims can share (DRAConsumableCapacity). A request of whole devices asks
// for devices of the memory of the device of the agent and the whole of that memory, so no other
// claim shares them, on a device that can be shared too. The memory of the device of the agent
// is set by the scheduler; without it the claim is rejected, not left to the request policy.
func (r *Runtime) claim(req session.KernelRequest, p plan) (*resourcev1.ResourceClaim, error) {
	var settled []string
	deviceMemory := req.CudaDeviceMemory
	if req.Device != nil {
		conditions, err := r.deviceConditions(*req.Device)
		if err != nil {
			return nil, err
		}
		settled, deviceMemory = conditions, req.Device.Memory
	}
	spec, err := r.claimSpec(p.devices, settled, deviceMemory)
	if err != nil {
		return nil, err
	}
	claim := &resourcev1.ResourceClaim{
		ObjectMeta: metav1.ObjectMeta{Name: claimName(req.Kernel.String()), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindClaim)},
		Spec:       spec,
	}
	return stamp(claim)
}

// claimSpec asks for the devices. settled are the conditions of the GPU of the request, nil for
// none: a request of whole devices then takes the devices of the memory deviceMemory.
func (r *Runtime) claimSpec(devices []device, settled []string, deviceMemory int64) (resourcev1.ResourceClaimSpec, error) {
	var none resourcev1.ResourceClaimSpec
	var reqs []resourcev1.DeviceRequest
	for _, d := range devices {
		exact := &resourcev1.ExactDeviceRequest{
			DeviceClassName: d.class, AllocationMode: resourcev1.DeviceAllocationModeExactCount, Count: d.count,
		}
		memory, selector := d.memory, r.shareSelector(settled...)
		if memory == nil {
			if deviceMemory <= 0 {
				return none, rejected(CodeBadResource, "the request of whole devices of the slot "+d.slot+" has no memory of the device of the agent")
			}
			memory = resource.NewQuantity(deviceMemory, resource.BinarySI)
			conditions := settled
			if settled == nil {
				conditions = []string{r.memoryCondition(deviceMemory)}
			}
			selector = r.selector(conditions...)
		}
		if len(selector) > resourcev1.CELSelectorExpressionMaxLength {
			return none, rejected(CodeBadResource, "the model names of the device of the slot "+d.slot+" make a selector over the length the cluster takes")
		}
		exact.Selectors = []resourcev1.DeviceSelector{{CEL: &resourcev1.CELDeviceSelector{Expression: selector}}}
		exact.Capacity = &resourcev1.CapacityRequirements{
			Requests: map[resourcev1.QualifiedName]resource.Quantity{resourcev1.QualifiedName(r.opts.GPUMemoryCapacity): *memory},
		}
		reqs = append(reqs, resourcev1.DeviceRequest{Name: sanitize(d.slot), Exactly: exact})
	}
	return resourcev1.ResourceClaimSpec{Devices: resourcev1.DeviceClaim{Requests: reqs}}, nil
}

func (r *Runtime) podGroup(req session.KernelRequest) (*schedulingv1beta1.PodGroup, error) {
	id := req.SessionID.String()
	group := &schedulingv1beta1.PodGroup{
		ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: r.opts.Namespace, Labels: map[string]string{
			LabelManaged: "true", LabelKind: KindPodGroup, LabelSession: id,
		}},
		Spec: schedulingv1beta1.PodGroupSpec{SchedulingPolicy: schedulingv1beta1.PodGroupSchedulingPolicy{
			Gang: &schedulingv1beta1.GangSchedulingPolicy{MinCount: req.ClusterSize},
		}},
	}
	return stamp(group)
}

// environ makes the environ Secret. Its hash covers the data and the record without the pull
// Secret, and the agent is no part of it, so the record and the agent of a repeated PrepareKernel
// may change.
func (r *Runtime) environ(req session.KernelRequest, rec prepared) (*corev1.Secret, error) {
	hashed := rec
	hashed.PullKey = ""
	hashedBody, err := json.Marshal(hashed)
	if err != nil {
		return nil, fmt.Errorf("encode the prepared objects: %w", err)
	}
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
	immutable := true
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: environName(req.Kernel.String()), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindEnviron),
			Annotations: map[string]string{AnnotationPrepared: string(hashedBody)},
		},
		Data:      data,
		Immutable: &immutable,
	}
	secret, err = stamp(secret)
	if err != nil {
		return nil, err
	}
	secret.Annotations[AnnotationPrepared] = string(body)
	secret.Annotations[AnnotationAgent] = req.AgentID.String()
	return secret, nil
}

// labelGroup adds the label of the kernel to the PodGroup of its session, after the hash of the
// group was taken, so the session of a kernel is found from the group when no other object of
// the kernel is left.
func (r *Runtime) labelGroup(ctx context.Context, group, kernel string) error {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	patch := []byte(`{"metadata":{"labels":{"` + LabelKernelPrefix + kernel + `":"true"}}}`)
	_, err = r.client.SchedulingV1beta1().PodGroups(r.opts.Namespace).Patch(ctx, group, types.MergePatchType, patch, metav1.PatchOptions{})
	if err != nil {
		return classifyCreate(err)
	}
	return nil
}

// CreateKernel creates the Job of a batch kernel or the Pod of another one, which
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
	// A kernel Pod never runs before the base policies hold: without them it accepts every connection.
	if !r.opts.DisableNetworkIsolation {
		if err := r.ensureBasePolicies(ctx); err != nil {
			return err
		}
		if err := r.ensureSessionPolicy(ctx, req); err != nil {
			return err
		}
	}
	if isBatch(req) {
		job, err := r.job(ctx, req, p, hasPull)
		if err != nil {
			return err
		}
		return ensureKernel(ctx, r, kernelObject[*batchv1.Job]{
			client: r.client.BatchV1().Jobs(ns), want: job, launch: launch{req: req, p: p, hasPull: hasPull, job: true},
			specOf: func(j *batchv1.Job) corev1.PodSpec { return j.Spec.Template.Spec },
		})
	}
	// An earlier version made a Job of every kernel with a startup command: one that exists is
	// the kernel, and no Pod is made beside it.
	if hasStartupCommand(req) {
		job, ok, err := find[*batchv1.Job](ctx, r.limit, r.client.BatchV1().Jobs(ns), req.Kernel.String())
		if err != nil {
			return err
		}
		if ok {
			l := launch{req: req, p: p, hasPull: hasPull, job: true}
			return r.keep(l, job.Spec.Template.Spec, job)
		}
	}
	pod, err := r.pod(ctx, req, p, hasPull)
	if err != nil {
		return err
	}
	return ensureKernel(ctx, r, kernelObject[*corev1.Pod]{
		client: r.client.CoreV1().Pods(ns), want: pod, launch: launch{req: req, p: p, hasPull: hasPull},
		specOf: func(p *corev1.Pod) corev1.PodSpec { return p.Spec },
	})
}

// launch is what the Pod of a kernel is made from.
type launch struct {
	req     session.KernelRequest
	p       plan
	hasPull bool
	job     bool // the object is a Job
}

// kernelObject is the Pod or Job CreateKernel wants.
type kernelObject[T metav1.Object] struct {
	client writer[T]
	want   T
	launch launch
	specOf func(T) corev1.PodSpec
}

// ensureKernel marks the environ Secret and creates the Pod or Job. One that exists succeeds when
// its hash is the wanted one or an earlier one of the same request (hashedEarlier). An unplaced kernel
// gets no new object: it succeeds on the one that exists and is retried without one, until the
// resource group selects a value of the cluster again.
func ensureKernel[T metav1.Object](ctx context.Context, r *Runtime, o kernelObject[T]) error {
	req := o.launch.req
	var cur T
	if unplaced(req) {
		found, ok, err := find[T](ctx, r.limit, o.client, o.want.GetName())
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("the resource group %s selects no node label value of %s in the execution environment", req.ResourceGroupID, req.NodeLabelKey)
		}
		cur = found
	} else {
		env, err := r.markCreated(ctx, req.Kernel.String())
		if err != nil {
			return err
		}
		// A release that ran after the mark does not see the object. The environ Secret it
		// deleted owns the object, so the garbage collector of the cluster deletes it, also
		// when this process stops here. It is set after the hash and is not in it.
		o.want.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "v1", Kind: "Secret", Name: env.Name, UID: env.UID}})
		found, created, err := obtain(ctx, r.limit, o.client, o.want)
		if err != nil || created {
			return err
		}
		cur = found
	}
	if sameSpec(cur, o.want) {
		return nil
	}
	return r.keep(o.launch, o.specOf(cur), cur)
}

// keep succeeds on the existing object cur with the spec when an earlier CreateKernel of the
// request can have made it, and is a spec conflict otherwise.
func (r *Runtime) keep(l launch, spec corev1.PodSpec, cur metav1.Object) error {
	earlier, err := r.hashedEarlier(l, spec, cur.GetAnnotations()[AnnotationHash])
	if err != nil || earlier {
		return err
	}
	return specConflict(cur.GetName())
}

// hashedEarlier reports whether hash is one an earlier CreateKernel of the request can have given:
// without the inputs of the kernel entrypoint (an earlier version, which also left the entrypoint
// writable and set no grace period), with the node pool in the hashed spec (an earlier version),
// without the health check (an earlier version, or a revision that had none yet), with another kind
// of a mount (an earlier version, which mounted the root, or a vfolder renamed from or to `.local`),
// with another runtime path (the label of the image changed since), with the first health check
// delayed by its initial delay (an earlier version), or several of them.
func (r *Runtime) hashedEarlier(l launch, cur corev1.PodSpec, hash string) (bool, error) {
	l.req.RuntimePath = runtimePathOf(cur)
	for _, previous := range []bool{false, true} {
		for _, delayedCheck := range []bool{false, true} {
			l.p.previous, l.p.delayedCheck = previous, delayedCheck
			got, err := r.hashOf(l, r.hashedSpec(l.req, l.p, l.hasPull))
			if err != nil || got == hash {
				return err == nil, err
			}
			found, err := r.hashedWithInputs(l, cur, hash)
			if err != nil || found {
				return found, err
			}
		}
	}
	return false, nil
}

// hashedWithInputs is hashedEarlier of the inputs of l.
func (r *Runtime) hashedWithInputs(l launch, cur corev1.PodSpec, hash string) (bool, error) {
	found, err := r.hashedBeforeHealthCheck(l, cur, hash)
	if err != nil || found {
		return found, err
	}
	p, changed := l.p.withKindsOf(cur)
	if !changed {
		return false, nil
	}
	l.p = p
	got, err := r.hashOf(l, r.hashedSpec(l.req, l.p, l.hasPull))
	if err != nil || got == hash {
		return err == nil, err
	}
	return r.hashedBeforeHealthCheck(l, cur, hash)
}

// hashedBeforeHealthCheck is hashedEarlier of the mounts of l.
func (r *Runtime) hashedBeforeHealthCheck(l launch, cur corev1.PodSpec, hash string) (bool, error) {
	found, err := r.hashedWithNodePool(l, cur, hash)
	if err != nil || found || l.req.HealthCheck == nil {
		return found, err
	}
	l.req.HealthCheck = nil
	got, err := r.hashOf(l, r.hashedSpec(l.req, l.p, l.hasPull))
	if err != nil || got == hash {
		return err == nil, err
	}
	return r.hashedWithNodePool(l, cur, hash)
}

// hashedWithNodePool reports whether hash is the one of the request with the node pool of the
// cluster in the hashed spec, as earlier versions made it. The pool is the node selector of the
// object, or, for one placed by node label values, the key of its node condition with the current
// pool value.
func (r *Runtime) hashedWithNodePool(l launch, cur corev1.PodSpec, hash string) (bool, error) {
	var pools []corev1.Toleration
	pool := func(key, value string) {
		pools = append(pools, corev1.Toleration{Key: key, Operator: corev1.TolerationOpEqual, Value: value, Effect: corev1.TaintEffectNoSchedule})
	}
	for key, value := range cur.NodeSelector {
		if key != archLabel {
			pool(key, value)
		}
	}
	if a := cur.Affinity; a != nil && a.NodeAffinity != nil && a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution != nil {
		for _, term := range a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms {
			for _, m := range term.MatchExpressions {
				pool(m.Key, r.opts.NodePoolValue)
			}
		}
	}
	for _, t := range pools {
		spec := r.podSpec(l.req, l.p, l.hasPull)
		delete(spec.NodeSelector, r.opts.NodePoolLabel)
		if spec.NodeSelector == nil {
			spec.NodeSelector = map[string]string{}
		}
		spec.NodeSelector[t.Key] = t.Value
		if !r.opts.ownToleration {
			spec.Tolerations = []corev1.Toleration{t}
		}
		got, err := r.hashOf(l, spec)
		if err != nil {
			return false, err
		}
		if got == hash {
			return true, nil
		}
	}
	return false, nil
}

// hashOf is the hash of the Pod or Job of the request with the spec.
func (r *Runtime) hashOf(l launch, spec corev1.PodSpec) (string, error) {
	if l.job {
		job, err := stamp(r.jobObject(l.req, spec))
		if err != nil {
			return "", err
		}
		return job.Annotations[AnnotationHash], nil
	}
	pod, err := stamp(r.podObject(l.req, spec))
	if err != nil {
		return "", err
	}
	return pod.Annotations[AnnotationHash], nil
}

// markCreated records on the environ Secret that the Pod or Job of the kernel is being asked
// for, before it is, and returns the Secret. From then on a kernel with no Pod and no Job is
// gone, not prepared.
func (r *Runtime) markCreated(ctx context.Context, kernel string) (*corev1.Secret, error) {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	patch := []byte(`{"metadata":{"annotations":{"` + AnnotationCreated + `":"true"}}}`)
	env, err := r.client.CoreV1().Secrets(r.opts.Namespace).Patch(ctx, environName(kernel), types.MergePatchType, patch, metav1.PatchOptions{})
	if apierrors.IsNotFound(err) {
		return nil, rejected(CodeNotFound, "the environ secret of the kernel "+kernel+" is not there; prepare it first")
	}
	if err != nil {
		return nil, classify(err)
	}
	return env, nil
}

// TerminateKernel deletes the Job (first, so it makes no Pod again), the Pod, the ResourceClaim and
// the PodGroup of the session of the kernel, and the environ Secret last, so that a repeated request still finds the
// session. An object that is absent is success. A Pod that outlived its grace period is
// deleted with a grace period of zero.
func (k *Kernels) TerminateKernel(ctx context.Context, name string) error {
	return k.ReleaseKernel(ctx, name, true)
}

// ReleaseKernel is TerminateKernel of a kernel that ended on its own. It deletes the PodGroup of
// the session only when deleteGroup is true: a kernel of an earlier generation of the session
// leaves it, because the new generation may have made a PodGroup of the same name.
func (k *Kernels) ReleaseKernel(ctx context.Context, name string, deleteGroup bool) error {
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
	background := metav1.DeletePropagationBackground
	if err := remove(ctx, r.limit, drop(r.client.BatchV1().Jobs(ns), name).with(metav1.DeleteOptions{PropagationPolicy: &background})); err != nil {
		return err
	}
	if err := r.deletePods(ctx, pods); err != nil {
		return err
	}
	if err := remove(ctx, r.limit, drop(r.client.ResourceV1().ResourceClaims(ns), claimName(name))); err != nil {
		return err
	}
	if deleteGroup && sessionID != "" && !r.opts.DisablePodGroups {
		if err := remove(ctx, r.limit, drop(r.client.SchedulingV1beta1().PodGroups(ns), sessionID)); err != nil {
			return err
		}
	}
	if deleteGroup && sessionID != "" && !r.opts.DisableNetworkIsolation {
		if err := remove(ctx, r.limit, drop(r.client.NetworkingV1().NetworkPolicies(ns), sessionPolicyName(sessionID))); err != nil {
			return err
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
	if r.opts.DisablePodGroups {
		return "", nil
	}
	groups, err := list[*schedulingv1beta1.PodGroupList](ctx, r.limit, r.client.SchedulingV1beta1().PodGroups(ns), LabelKernelPrefix+name)
	if err != nil || len(groups.Items) == 0 {
		return "", err
	}
	return groups.Items[0].Name, nil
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
