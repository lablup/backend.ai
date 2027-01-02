package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
)

const (
	devicesClaim   = "devices"
	shmVolume      = "shm"
	entrypointVol  = "entrypoint"
	bootstrapVol   = "bootstrap"
	bootstrapKey   = resourceopts.BootstrapEnvironName
	shmPath        = "/dev/shm"
	nodeNameField  = "metadata.name"
	archLabel      = "kubernetes.io/arch"
	initName       = "entrypoint"
	entrypointFile = "entrypoint"
)

// ServicePortName is the name of the first revision port on the Pod of a replica. A Service
// refers to the port by it, so that it reaches the replicas of every revision.
const ServicePortName = "bai-app"

// kernelLabels are the management labels of the objects of a kernel.
func kernelLabels(req session.KernelRequest, kind string) map[string]string {
	l := map[string]string{
		LabelManaged: "true", LabelKind: kind,
		LabelSession: req.SessionID.String(), LabelKernel: req.Kernel.String(),
	}
	if role, ok := labelValue(req.ClusterRole); ok {
		l[LabelRole] = role
	}
	if req.NetworkID != nil {
		l[LabelNetwork] = req.NetworkID.String()
	}
	if !req.ProjectID.IsZero() {
		l[LabelProject] = req.ProjectID.String()
	}
	return l
}

// scopeLabels are the labels the metrics of a Pod are scoped by. They are put on the object after
// stamp, so that they are not in its hash: a CreateKernel that repeats for a Pod made before the
// labels existed still finds the same spec.
func scopeLabels(req session.KernelRequest) map[string]string {
	l := map[string]string{}
	if !req.DomainID.IsZero() {
		l[LabelDomain] = req.DomainID.String()
	}
	if req.OwnerID != nil {
		l[LabelUser] = req.OwnerID.String()
	}
	if !req.ResourceGroupID.IsZero() {
		l[LabelResourceGroup] = req.ResourceGroupID.String()
	}
	if req.DeploymentID != nil {
		l[LabelDeployment] = req.DeploymentID.String()
	}
	return l
}

// annotateMetrics writes the metrics endpoint on a Pod or a Pod template, and nothing for nil.
// For the Pod of a kernel it is called after stamp, like declareRevisionPorts.
func annotateMetrics(meta *metav1.ObjectMeta, m *metricsendpoint.Endpoint) {
	if m == nil {
		return
	}
	if meta.Annotations == nil {
		meta.Annotations = map[string]string{}
	}
	meta.Annotations[AnnotationMetricsPort] = strconv.Itoa(int(m.Port))
	meta.Annotations[AnnotationMetricsPath] = m.Path
}

// declareRevisionPorts declares the revision ports of the request on the kernel container, the
// first one with ServicePortName, before the preopen ports; a port of both is declared once. It
// is called after stamp, so that the ports are not in the hash: a CreateKernel that repeats for a
// Pod made without them still finds the same spec.
func declareRevisionPorts(spec *corev1.PodSpec, req session.KernelRequest) {
	if len(req.RevisionPorts) == 0 {
		return
	}
	var ports []corev1.ContainerPort
	declared := map[int32]bool{}
	for _, port := range req.RevisionPorts {
		if !declared[port] {
			declared[port] = true
			ports = append(ports, corev1.ContainerPort{ContainerPort: port})
		}
	}
	ports[0].Name = ServicePortName
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if c.Name != containerName {
			continue
		}
		for _, p := range c.Ports {
			if !declared[p.ContainerPort] {
				ports = append(ports, p)
			}
		}
		c.Ports = ports
	}
}

// terminationGrace is how long a kernel Pod has to end: longer than the time the kernel
// entrypoint gives its children, and the default of Kubernetes.
const terminationGrace = kernelentrypoint.DefaultStopTimeout + 20*time.Second

// hasStartupCommand reports whether the request has a startup command.
func hasStartupCommand(req session.KernelRequest) bool {
	return req.StartupCommand != nil && *req.StartupCommand != ""
}

// isBatch reports whether the kernel runs as a Job: it has the startup command of a batch
// session.
func isBatch(req session.KernelRequest) bool {
	return req.SessionType == session.KindBatch && hasStartupCommand(req)
}

// pod returns the Pod of the kernel. hasPull is whether a pull Secret of the registry exists.
func (r *Runtime) pod(ctx context.Context, req session.KernelRequest, p plan, hasPull bool) (*corev1.Pod, error) {
	pod, err := stamp(r.podObject(req, r.hashedSpec(req, p, hasPull)))
	if err != nil {
		return nil, err
	}
	maps.Copy(pod.Labels, scopeLabels(req))
	annotateMetrics(&pod.ObjectMeta, req.Metrics)
	declareRevisionPorts(&pod.Spec, req)
	if pod.Spec.Affinity, err = r.affinity(ctx, req); err != nil {
		return nil, err
	}
	r.selectGroupNodes(&pod.Spec, req)
	return pod, nil
}

// job returns the Job of a batch kernel.
func (r *Runtime) job(ctx context.Context, req session.KernelRequest, p plan, hasPull bool) (*batchv1.Job, error) {
	job, err := stamp(r.jobObject(req, r.hashedSpec(req, p, hasPull)))
	if err != nil {
		return nil, err
	}
	maps.Copy(job.Spec.Template.Labels, scopeLabels(req))
	declareRevisionPorts(&job.Spec.Template.Spec, req)
	if job.Spec.Template.Spec.Affinity, err = r.affinity(ctx, req); err != nil {
		return nil, err
	}
	r.selectGroupNodes(&job.Spec.Template.Spec, req)
	return job, nil
}

// podObject is the Pod of the kernel with the spec, as its hash is taken from.
func (r *Runtime) podObject(req session.KernelRequest, spec corev1.PodSpec) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: req.Kernel.String(), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindPod)},
		Spec:       spec,
	}
}

// jobObject is podObject of a batch kernel.
func (r *Runtime) jobObject(req session.KernelRequest, spec corev1.PodSpec) *batchv1.Job {
	var one, none int32 = 1, 0
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: req.Kernel.String(), Namespace: r.opts.Namespace, Labels: kernelLabels(req, KindJob)},
		Spec: batchv1.JobSpec{
			Completions: &one, Parallelism: &one, BackoffLimit: &none,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: kernelLabels(req, KindPod)},
				Spec:       spec,
			},
		},
	}
}

// hashedSpec is the Pod spec the hash is taken from. With a node label key, the node selector and
// the toleration of the node pool are left out, so that a change of the label of the cluster is no
// spec conflict; selectGroupNodes places the Pod after the hash.
func (r *Runtime) hashedSpec(req session.KernelRequest, p plan, hasPull bool) corev1.PodSpec {
	spec := r.podSpec(req, p, hasPull)
	if req.NodeLabelKey != "" {
		delete(spec.NodeSelector, r.opts.NodePoolLabel)
		spec.Tolerations = nil
	}
	return spec
}

// unplaced reports whether the cluster of the kernel has a node label key and the resource group
// selects no value of it: the node pool of the cluster may be of another resource group.
func unplaced(req session.KernelRequest) bool {
	return req.NodeLabelKey != "" && len(req.NodeLabelValues) == 0
}

// selectGroupNodes places the Pod on the nodes of the resource group: a required node condition on
// the node label key of the request and not on its excluded nodes, and one toleration for each
// value. Without a key or a value the spec is not changed. It is called after stamp, so that none
// of them is in the hash: a CreateKernel that repeats after they changed still finds the same spec.
func (r *Runtime) selectGroupNodes(spec *corev1.PodSpec, req session.KernelRequest) {
	key, values := req.NodeLabelKey, req.NodeLabelValues
	if key == "" || len(values) == 0 {
		return
	}
	for _, v := range values {
		spec.Tolerations = append(spec.Tolerations, corev1.Toleration{
			Key: key, Operator: corev1.TolerationOpEqual, Value: v, Effect: corev1.TaintEffectNoSchedule,
		})
	}
	if r.opts.ownToleration {
		spec.Tolerations = append(spec.Tolerations, *r.opts.NodePoolToleration)
	}
	if spec.Affinity == nil {
		spec.Affinity = &corev1.Affinity{}
	}
	if spec.Affinity.NodeAffinity == nil {
		spec.Affinity.NodeAffinity = &corev1.NodeAffinity{}
	}
	term := corev1.NodeSelectorTerm{MatchExpressions: []corev1.NodeSelectorRequirement{{
		Key: key, Operator: corev1.NodeSelectorOpIn, Values: slices.Clone(values),
	}}}
	// A field condition takes one value: one for each node.
	for _, node := range req.ExcludedNodes {
		term.MatchFields = append(term.MatchFields, corev1.NodeSelectorRequirement{
			Key: nodeNameField, Operator: corev1.NodeSelectorOpNotIn, Values: []string{node},
		})
	}
	spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution = &corev1.NodeSelector{
		NodeSelectorTerms: []corev1.NodeSelectorTerm{term},
	}
}

func (r *Runtime) podSpec(req session.KernelRequest, p plan, hasPull bool) corev1.PodSpec {
	o := r.opts
	hostname := req.ClusterHostname
	if hostname == "" {
		hostname = req.Kernel.String()
	}
	f := false
	spec := corev1.PodSpec{
		RestartPolicy:                corev1.RestartPolicyNever,
		AutomountServiceAccountToken: &f,
		EnableServiceLinks:           &f,
		ServiceAccountName:           o.KernelServiceAccount,
		Hostname:                     hostname,
		NodeSelector:                 map[string]string{o.NodePoolLabel: o.NodePoolValue},
		Tolerations:                  []corev1.Toleration{*o.NodePoolToleration},
		SecurityContext:              &corev1.PodSecurityContext{SupplementalGroups: r.dataGroups(req)},
	}
	if req.Architecture != "" {
		spec.NodeSelector[archLabel] = kubeArch(req.Architecture)
	}
	if req.NetworkID != nil {
		spec.Subdomain = serviceName(req.NetworkID.String())
		// Kubernetes puts the subdomain in the DNS name of the Pod, not in its search list: add
		// the domain of the Service, so that the short hostname of another kernel resolves.
		spec.DNSConfig = &corev1.PodDNSConfig{Searches: []string{fmt.Sprintf("%s.%s.svc.%s", spec.Subdomain, o.Namespace, o.ClusterDomain)}}
	}
	if hasPull && req.RegistryID != nil {
		spec.ImagePullSecrets = []corev1.LocalObjectReference{{Name: pullName(req.RegistryID.String())}}
	}
	if p.gang {
		name := req.SessionID.String()
		spec.SchedulingGroup = &corev1.PodSchedulingGroup{PodGroupName: &name}
	}
	if len(p.devices) > 0 {
		claim := claimName(req.Kernel.String())
		spec.ResourceClaims = []corev1.PodResourceClaim{{Name: devicesClaim, ResourceClaimName: &claim}}
	}
	if !p.previous {
		grace := int64(terminationGrace / time.Second)
		spec.TerminationGracePeriodSeconds = &grace
	}
	spec.Volumes = r.volumes(req, p)
	spec.InitContainers = r.entrypointInit()
	spec.Containers = []corev1.Container{r.container(req, p)}
	return spec
}

// entrypointInit is the initContainer that copies the kernel entrypoint, none without an
// entrypoint image.
func (r *Runtime) entrypointInit() []corev1.Container {
	o := r.opts
	if o.EntrypointImage == "" {
		return nil
	}
	return []corev1.Container{{
		Name: initName, Image: o.EntrypointImage,
		Command:      []string{"cp", "-r", "/entrypoint/.", o.EntrypointDir},
		Resources:    *o.EntrypointResources.DeepCopy(),
		VolumeMounts: []corev1.VolumeMount{{Name: entrypointVol, MountPath: o.EntrypointDir}},
	}}
}

// dataGID returns the group of the files of the vfolders of the kernel: the one of the request,
// else Options.DataGID. It is false for a kernel with no vfolder or no group.
func (r *Runtime) dataGID(req session.KernelRequest) (int32, bool) {
	gid := r.opts.DataGID
	if req.DataGID != nil {
		gid = *req.DataGID
	}
	return gid, gid != 0 && len(req.Mounts) > 0
}

// dataGroups returns the supplemental groups of the Pod: the data gid of the vfolders.
func (r *Runtime) dataGroups(req session.KernelRequest) []int64 {
	if gid, ok := r.dataGID(req); ok {
		return []int64{int64(gid)}
	}
	return nil
}

// affinity prefers the node of the agent sokovan chose.
func (r *Runtime) affinity(ctx context.Context, req session.KernelRequest) (*corev1.Affinity, error) {
	if r.opts.Directory == nil {
		return nil, nil
	}
	node, ok, err := r.opts.Directory.NodeName(ctx, req.AgentID)
	if err != nil {
		return nil, fmt.Errorf("find the node of the agent %s: %w", req.AgentID, err)
	}
	if !ok {
		return nil, nil
	}
	return &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: []corev1.PreferredSchedulingTerm{{
			Weight: r.opts.AffinityWeight,
			Preference: corev1.NodeSelectorTerm{MatchFields: []corev1.NodeSelectorRequirement{{
				Key: nodeNameField, Operator: corev1.NodeSelectorOpIn, Values: []string{node},
			}}},
		}},
	}}, nil
}

func (r *Runtime) volumes(req session.KernelRequest, p plan) []corev1.Volume {
	out := dataVolumes(p)
	if req.BootstrapScript != nil {
		out = append(out, corev1.Volume{Name: bootstrapVol, VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: environName(req.Kernel.String()),
				Items:      []corev1.KeyToPath{{Key: bootstrapKey, Path: bootstrapKey}},
			},
		}})
	}
	return append(out, r.entrypointVolumes()...)
}

// dataVolumes are the volumes of the vfolders and of the shared memory of the plan.
func dataVolumes(p plan) []corev1.Volume {
	var out []corev1.Volume
	for _, pvc := range p.pvcs() {
		out = append(out, corev1.Volume{Name: pvc, VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: pvc},
		}})
	}
	if p.shmem != nil {
		out = append(out, corev1.Volume{Name: shmVolume, VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory, SizeLimit: p.shmem},
		}})
	}
	return out
}

// entrypointVolumes is the volume the entrypoint is copied to, none without an entrypoint image.
func (r *Runtime) entrypointVolumes() []corev1.Volume {
	if r.opts.EntrypointImage == "" {
		return nil
	}
	return []corev1.Volume{{Name: entrypointVol, VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
}

// containerContent is what the container of a kernel and the one of a replica differ in.
type containerContent struct {
	image string
	env   []corev1.EnvVar
	// mounts follow the ones of the vfolders and of the shared memory.
	mounts []corev1.VolumeMount
	ports  []corev1.ContainerPort
	// args are the arguments of the entrypoint.
	args []string
	// writableEntrypoint is for the spec of an earlier version.
	writableEntrypoint bool
	health             *session.HealthCheck
	delayedCheck       bool
}

func (r *Runtime) container(req session.KernelRequest, p plan) corev1.Container {
	content := containerContent{
		image: req.Image, env: r.env(req, p),
		writableEntrypoint: p.previous, health: req.HealthCheck, delayedCheck: p.delayedCheck,
	}
	if req.BootstrapScript != nil {
		content.mounts = []corev1.VolumeMount{{Name: bootstrapVol, MountPath: r.opts.BootstrapDir, ReadOnly: true}}
	}
	for _, port := range req.PreopenPorts {
		content.ports = append(content.ports, corev1.ContainerPort{ContainerPort: port})
	}
	if !p.previous {
		content.args = imageArgs(req)
	}
	return r.newContainer(p, content)
}

// newContainer is the main container with the resources and the mounts of the plan.
func (r *Runtime) newContainer(p plan, content containerContent) corev1.Container {
	o := r.opts
	root := int64(0)
	c := corev1.Container{
		Name: containerName, Image: content.image, ImagePullPolicy: corev1.PullIfNotPresent,
		Env:                      content.env,
		SecurityContext:          &corev1.SecurityContext{RunAsUser: &root},
		TerminationMessagePolicy: corev1.TerminationMessageFallbackToLogsOnError,
		Ports:                    content.ports,
	}
	for _, m := range p.mounts {
		c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: m.pvc, MountPath: m.dest, SubPath: m.subPath, ReadOnly: m.readOnly})
	}
	if p.shmem != nil {
		c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: shmVolume, MountPath: shmPath})
	}
	c.VolumeMounts = append(c.VolumeMounts, content.mounts...)
	res := corev1.ResourceRequirements{}
	if p.cpu != nil || p.mem != nil {
		res.Limits = make(corev1.ResourceList)
		if p.cpu != nil {
			res.Limits[corev1.ResourceCPU] = *p.cpu
		}
		if p.mem != nil {
			res.Limits[corev1.ResourceMemory] = *p.mem
		}
		res.Requests = res.Limits.DeepCopy()
	}
	if len(p.devices) > 0 {
		res.Claims = []corev1.ResourceClaim{{Name: devicesClaim}}
	}
	c.Resources = res
	if o.EntrypointImage != "" {
		c.Command = []string{o.EntrypointDir + "/" + entrypointFile}
		c.Args = content.args
		// The user runs as root may not change the binary the next start of it runs.
		c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{Name: entrypointVol, MountPath: o.EntrypointDir, ReadOnly: !content.writableEntrypoint})
		ready := &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
			TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(o.ReadinessPort)},
		}}
		if content.health == nil {
			c.ReadinessProbe = ready
		} else {
			// A startup probe that fails ends the container: it never gives up, so that the
			// start timeout of the session stays the one limit, as with the readiness probe.
			ready.FailureThreshold = math.MaxInt32
			c.StartupProbe = ready
		}
	}
	if content.health != nil {
		c.ReadinessProbe = appProbe(*content.health)
		if content.delayedCheck {
			c.ReadinessProbe.InitialDelaySeconds = probeSeconds(content.health.InitialDelay)
		}
	}
	return c
}

// imageArgs are the arguments of the entrypoint: the command of the image after `--`, for a
// kernel that runs it and has no startup command.
func imageArgs(req session.KernelRequest) []string {
	if !req.RunsImageCommand || hasStartupCommand(req) || len(req.ImageCommand) == 0 {
		return nil
	}
	args := []string{"--"}
	for _, a := range req.ImageCommand {
		args = append(args, literal(a))
	}
	return args
}

// appProbe is the readiness probe of the application of a kernel. It starts at once: the
// InitialDelay of the health check is not a wait before the first check.
func appProbe(h session.HealthCheck) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler:     corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromInt32(h.Port), Path: h.Path}},
		PeriodSeconds:    probeSeconds(h.Interval),
		TimeoutSeconds:   probeSeconds(h.MaxWaitTime),
		FailureThreshold: h.MaxRetries,
	}
}

// probeSeconds rounds a time up to the whole seconds a probe takes.
func probeSeconds(s float64) int32 {
	return int32(min(math.Ceil(s), math.MaxInt32))
}

// env returns the environment of the container: the user environ by reference to the environ
// Secret, then the variables the kernel entrypoint reads. A name of the entrypoint is never taken
// from the user environ.
func (r *Runtime) env(req session.KernelRequest, p plan) []corev1.EnvVar {
	var out []corev1.EnvVar
	secret := environName(req.Kernel.String())
	var userNames []string
	for _, k := range slices.Sorted(maps.Keys(req.Environ)) {
		if !p.previous && slices.Contains(kernelentrypoint.EnvNames(), k) {
			continue
		}
		userNames = append(userNames, k)
		out = append(out, corev1.EnvVar{Name: k, ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: k},
		}})
	}
	dataGIDText := ""
	if gid, ok := r.dataGID(req); ok {
		dataGIDText = strconv.Itoa(int(gid))
	}
	out = append(out, r.contractEnv(contractValues{
		kernel: req.Kernel.String(), session: req.SessionID.String(),
		clusterSize: req.ClusterSize, role: req.ClusterRole, idx: req.ClusterIdx, rank: req.LocalRank, host: req.ClusterHostname,
		uid: req.UID, gid: req.MainGID, dataGID: dataGIDText, groups: req.SupplementaryGID, sudo: req.UseSudo,
		preopen: req.PreopenPorts, startup: req.StartupCommand,
		sessionType: req.SessionType, runtimePath: req.RuntimePath, apps: req.Apps, mounts: p.mounts,
	}, p.previous)...)
	// The entrypoint refuses to start without the list, so it is set also when it is empty.
	if !p.previous {
		out = append(out, corev1.EnvVar{Name: kernelentrypoint.EnvUserEnvironNames, Value: strings.Join(userNames, ",")})
	}
	return out
}

// contractValues are the values of the variables the kernel entrypoint reads. An empty one is
// not set.
type contractValues struct {
	kernel, session string
	clusterSize     int32
	role            string
	idx, rank       int32
	host            string
	uid, gid        *int32
	dataGID         string
	groups          []int32
	sudo            bool
	preopen         []int32
	startup         *string
	sessionType     session.Kind
	runtimePath     string
	apps            []session.App
	mounts          []mount
}

// contractEnv are the variables of the values. previous leaves out what the version before the
// inputs of the kernel entrypoint did not set.
func (r *Runtime) contractEnv(v contractValues, previous bool) []corev1.EnvVar {
	plain := [][2]string{
		{"BACKENDAI_KERNEL_ID", v.kernel},
		{"BACKENDAI_SESSION_ID", v.session},
		{"BACKENDAI_CLUSTER_SIZE", strconv.Itoa(int(v.clusterSize))},
		{"BACKENDAI_CLUSTER_ROLE", v.role},
		{"BACKENDAI_CLUSTER_IDX", strconv.Itoa(int(v.idx))},
		{"BACKENDAI_CLUSTER_LOCAL_RANK", strconv.Itoa(int(v.rank))},
		{"BACKENDAI_CLUSTER_HOST", v.host},
		{kernelentrypoint.EnvUID, intText(v.uid)},
		{kernelentrypoint.EnvGID, intText(v.gid)},
		{kernelentrypoint.EnvDataGID, v.dataGID},
		{kernelentrypoint.EnvAdditionalGIDs, joinInts(v.groups)},
		{kernelentrypoint.EnvUseSudo, strconv.FormatBool(v.sudo)},
		{kernelentrypoint.EnvPreopenPorts, joinInts(v.preopen)},
	}
	if v.startup != nil {
		plain = append(plain, [2]string{kernelentrypoint.EnvStartupCommand, *v.startup})
	}
	if !previous {
		plain = append(plain,
			[2]string{kernelentrypoint.EnvSessionType, string(v.sessionType)},
			[2]string{kernelentrypoint.EnvRuntimePath, v.runtimePath},
			[2]string{kernelentrypoint.EnvApps, appsText(v.apps)},
			[2]string{kernelentrypoint.EnvMounts, mountsText(v.mounts)},
			[2]string{kernelentrypoint.EnvReadinessPort, strconv.Itoa(int(r.opts.ReadinessPort))},
			[2]string{kernelentrypoint.EnvBootstrapDir, r.opts.BootstrapDir},
		)
	}
	var out []corev1.EnvVar
	for _, kv := range plain {
		if kv[1] == "" {
			continue
		}
		value := kv[1]
		if !previous {
			value = literal(value)
		}
		out = append(out, corev1.EnvVar{Name: kv[0], Value: value})
	}
	return out
}

// literal returns the value of a variable that the container gets as text: Kubernetes replaces
// $(NAME) in a value by the variable NAME, and $$ by $.
func literal(text string) string {
	return strings.ReplaceAll(text, "$", "$$")
}

// runtimePathOf is the runtime path in the environment of the spec, empty for none.
func runtimePathOf(spec corev1.PodSpec) string {
	for _, c := range spec.Containers {
		for _, v := range c.Env {
			if v.Name == kernelentrypoint.EnvRuntimePath {
				return strings.ReplaceAll(v.Value, "$$", "$")
			}
		}
	}
	return ""
}

// appsText is the JSON of the apps, empty for none.
func appsText(apps []session.App) string {
	var out []kernelentrypoint.App
	for _, a := range apps {
		out = append(out, kernelentrypoint.App{Name: a.Name, Protocol: string(a.Protocol), Ports: []int{int(a.Port)}})
	}
	return jsonText(out)
}

// mountsText is the JSON of the mounts, empty for none. The kind is the one of the subPath, so
// that it follows withKindsOf.
func mountsText(mounts []mount) string {
	var out []kernelentrypoint.Mount
	for _, m := range mounts {
		kind := kernelentrypoint.MountVFolder
		if m.subPath == m.userDir {
			kind = kernelentrypoint.MountUserDirectory
		}
		out = append(out, kernelentrypoint.Mount{Path: m.dest, Kind: kind})
	}
	return jsonText(out)
}

// jsonText is the JSON of a list of strings and numbers, empty for an empty list. Encoding such
// a list does not fail.
func jsonText[T any](list []T) string {
	if len(list) == 0 {
		return ""
	}
	b, _ := json.Marshal(list)
	return string(b)
}
