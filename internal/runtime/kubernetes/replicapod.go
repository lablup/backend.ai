package kubernetes

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// The values of the cluster variables of a replica of one container, those of the one kernel of a
// session.
const (
	replicaRole     = "main"
	replicaHostname = "main1"
	replicaIdx      = 1
)

// resourcePlan is the plan of the resources of the container of a replica.
func (r *Runtime) resourcePlan(c container.ContainerSpec) (plan, error) {
	var p plan
	var devices int32
	if c.Devices != nil {
		devices = c.Devices.Count
	}
	for _, res := range c.Resources {
		if err := r.addSlot(&p, session.Slot{SlotName: res.SlotName, Quantity: res.Quantity}, devices); err != nil {
			return plan{}, err
		}
	}
	if c.Devices != nil && len(p.devices) == 0 {
		return plan{}, rejected(CodeBadResource, "the request of a GPU has no device slot")
	}
	return p, nil
}

// replicaPlan is resolve for the container of a replica.
func (r *Runtime) replicaPlan(c container.ContainerSpec) (plan, error) {
	p, err := r.resourcePlan(c)
	if err != nil {
		return plan{}, err
	}
	if c.SharedMem > 0 {
		p.addShmem(c.SharedMem)
	}
	if err := checkEnvironNames(c.Env); err != nil {
		return plan{}, err
	}
	if err := checkEnvironNames(c.SecretEnv); err != nil {
		return plan{}, err
	}
	for _, m := range c.Mounts {
		mt, err := r.resolveMount(m, c.Owner.User)
		if err != nil {
			return plan{}, err
		}
		p.mounts = append(p.mounts, mt)
	}
	return p, nil
}

// replicaLabels are the labels of the Deployment of a replica group and, with the kind
// KindReplica and the revision, of its Pods.
func replicaLabels(spec replicagroup.ReplicaGroupSpec, owner container.Owner, kind string) map[string]string {
	l := map[string]string{
		LabelManaged: "true", LabelKind: kind,
		LabelReplicaGroup: spec.Group.String(), LabelDeployment: spec.Deployment.String(),
		LabelWorkload: spec.Deployment.String(),
	}
	if !owner.Domain.IsZero() {
		l[LabelDomain] = owner.Domain.String()
	}
	if !owner.Project.IsZero() {
		l[LabelProject] = owner.Project.String()
	}
	if owner.User != nil {
		l[LabelUser] = owner.User.String()
	}
	if !spec.ResourceGroup.IsZero() {
		l[LabelResourceGroup] = spec.ResourceGroup.String()
	}
	return l
}

// replicaClaimSpec is the claim of the GPUs of one replica, with the conditions of the request.
func (r *Runtime) replicaClaimSpec(req *container.DeviceRequest, p plan) (resourcev1.ResourceClaimSpec, error) {
	var settled []string
	var memory int64
	if req != nil {
		memory = req.MemoryBytes
		if memory > 0 {
			settled = append(settled, r.memoryCondition(memory))
		}
		if m := req.Model; m != nil {
			condition, err := r.modelCondition(*m)
			if err != nil {
				return resourcev1.ResourceClaimSpec{}, err
			}
			settled = append(settled, condition)
		}
	}
	return r.claimSpec(p.devices, settled, memory)
}

// modelCondition matches the devices of the model: one of its names, or, with Unnamed, no name.
func (r *Runtime) modelCondition(m container.DeviceModel) (string, error) {
	var models []session.DeviceModelName
	for _, n := range m.Names {
		models = append(models, session.DeviceModelName(n))
	}
	named, ok := r.namedCondition(models)
	switch {
	case ok && m.Unnamed:
		return "((" + named + ") || " + r.unnamedCondition() + ")", nil
	case ok:
		return named, nil
	case m.Unnamed:
		return r.unnamedCondition(), nil
	}
	return "", rejected(CodeBadResource, "the device model has no model name of the driver "+r.opts.GPUDriver)
}

// templateContent is what the Pod template of a revision is made from, besides the group.
type templateContent struct {
	revision replicagroup.RevisionSpec
	plan     plan
}

// replicaTemplate is the Pod template of the revision of the group.
func (r *Runtime) replicaTemplate(spec replicagroup.ReplicaGroupSpec, t templateContent) (corev1.PodTemplateSpec, error) {
	rev, p := t.revision, t.plan
	c := rev.Container
	labels := replicaLabels(spec, c.Owner, KindReplica)
	labels[LabelRevision] = rev.Revision.String()
	// The Service of the group selects this label; whether a Pod takes requests is its Ready.
	labels[LabelReceiving] = "true"
	o := r.opts
	f := false
	// Drain is rounded up to whole seconds.
	drain := int64(math.Ceil(rev.Drain.Seconds()))
	grace := drain + int64(terminationGrace/time.Second)
	pod := corev1.PodSpec{
		RestartPolicy:                 corev1.RestartPolicyAlways,
		AutomountServiceAccountToken:  &f,
		EnableServiceLinks:            &f,
		ServiceAccountName:            o.KernelServiceAccount,
		Hostname:                      replicaHostname,
		NodeSelector:                  map[string]string{LabelResourceGroup: spec.ResourceGroup.String()},
		Tolerations:                   []corev1.Toleration{{Key: o.NodeLabelKey, Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}},
		SecurityContext:               &corev1.PodSecurityContext{},
		TerminationGracePeriodSeconds: &grace,
		Volumes:                       append(dataVolumes(p), r.entrypointVolumes()...),
		InitContainers:                r.entrypointInit(),
		// A node taken out of the environment keeps the label of its resource group. The value of
		// NodeLabelKey is not named: the template stays when the values of the group change.
		// LabelUnschedulable keeps a new replica off a node that takes no new work; a running one
		// stays.
		Affinity: &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{
				MatchExpressions: []corev1.NodeSelectorRequirement{
					{Key: o.NodeLabelKey, Operator: corev1.NodeSelectorOpExists},
					{Key: LabelUnschedulable, Operator: corev1.NodeSelectorOpDoesNotExist},
				},
			}}},
		}},
	}
	if o.ownToleration {
		pod.Tolerations = append(pod.Tolerations, *o.NodePoolToleration)
	}
	if c.Image.Architecture != "" {
		pod.NodeSelector[archLabel] = kubeArch(c.Image.Architecture)
	}
	if o.DataGID != 0 && len(c.Mounts) > 0 {
		pod.SecurityContext.SupplementalGroups = []int64{int64(o.DataGID)}
	}
	secret := replicaSecretName(spec.Group.String(), rev.Revision.String())
	// Also with no credential yet: the Pods made after one is registered pull with it.
	if c.Image.Registry != nil {
		pod.ImagePullSecrets = []corev1.LocalObjectReference{{Name: pullName(c.Image.Registry.String())}}
	}
	if len(p.devices) > 0 {
		claim := claimTemplateName(spec.Group.String(), rev.Revision.String())
		pod.ResourceClaims = []corev1.PodResourceClaim{{Name: devicesClaim, ResourceClaimTemplateName: &claim}}
	}
	content := r.replicaContent(c, p, secret)
	if c.Start.Bootstrap != "" {
		pod.Volumes = append(pod.Volumes, corev1.Volume{Name: bootstrapVol, VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{SecretName: secret, Items: []corev1.KeyToPath{{Key: bootstrapKey, Path: bootstrapKey}}},
		}})
		content.mounts = []corev1.VolumeMount{{Name: bootstrapVol, MountPath: o.BootstrapDir, ReadOnly: true}}
	}
	main := r.newContainer(p, content)
	if drain > 0 {
		main.Lifecycle = &corev1.Lifecycle{PreStop: &corev1.LifecycleHandler{Sleep: &corev1.SleepAction{Seconds: drain}}}
	}
	pod.Containers = []corev1.Container{main}
	meta := metav1.ObjectMeta{Labels: labels}
	annotateMetrics(&meta, rev.Metrics)
	return corev1.PodTemplateSpec{ObjectMeta: meta, Spec: pod}, nil
}

// replicaContent is the containerContent of a replica: the user environ is in the template as
// text, the secret environ by reference to the Secret, and the variables of a kernel and a
// session id are not set. A reference is optional, so that a variable taken out of SecretEnv does
// not stop the next container.
func (r *Runtime) replicaContent(c container.ContainerSpec, p plan, secret string) containerContent {
	var env []corev1.EnvVar
	var userNames []string
	names := slices.Collect(maps.Keys(c.Env))
	names = slices.AppendSeq(names, maps.Keys(c.SecretEnv))
	slices.Sort(names)
	optional := true
	for _, k := range slices.Compact(names) {
		if slices.Contains(kernelentrypoint.EnvNames(), k) {
			continue
		}
		userNames = append(userNames, k)
		if _, isSecret := c.SecretEnv[k]; !isSecret {
			env = append(env, corev1.EnvVar{Name: k, Value: literal(c.Env[k])})
			continue
		}
		env = append(env, corev1.EnvVar{Name: k, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: k, Optional: &optional,
		}}})
	}
	dataGID := ""
	if r.opts.DataGID != 0 && len(c.Mounts) > 0 {
		dataGID = strconv.Itoa(int(r.opts.DataGID))
	}
	var startup *string
	if c.Start.Script != "" {
		startup = &c.Start.Script
	}
	env = append(env, r.contractEnv(contractValues{
		clusterSize: 1, role: replicaRole, idx: replicaIdx, host: replicaHostname,
		uid: c.User.UID, gid: c.User.GID, dataGID: dataGID, groups: c.User.Groups, sudo: c.User.Sudo,
		startup: startup, sessionType: session.KindInference, runtimePath: c.Start.RuntimePath, apps: c.Apps, mounts: p.mounts,
	}, false)...)
	env = append(env, corev1.EnvVar{Name: kernelentrypoint.EnvUserEnvironNames, Value: strings.Join(userNames, ",")})
	content := containerContent{image: c.Image.Name, env: env, health: c.Health}
	declared := map[int32]bool{}
	for _, port := range c.Ports {
		if !declared[port] {
			declared[port] = true
			content.ports = append(content.ports, corev1.ContainerPort{ContainerPort: port})
		}
	}
	if len(content.ports) > 0 {
		content.ports[0].Name = ServicePortName
	}
	if startup == nil && len(c.Start.ImageCommand) > 0 {
		content.args = []string{"--"}
		for _, a := range c.Start.ImageCommand {
			content.args = append(content.args, literal(a))
		}
	}
	return content
}
