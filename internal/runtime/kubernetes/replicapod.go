package kubernetes

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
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

// unsupportedContent rejects the content of a revision the runtime does not apply yet. An error
// of another type is to be retried.
func (r *Runtime) unsupportedContent(ctx context.Context, c container.ContainerSpec) error {
	if c.Devices != nil {
		return rejected(CodeNoReplicaGPU, "a replica with a GPU is not supported yet")
	}
	for _, res := range c.Resources {
		if _, isDevice := r.opts.DeviceClasses[res.SlotName]; isDevice && strings.Trim(res.Quantity, "0.") != "" {
			return rejected(CodeNoReplicaGPU, "a replica with a GPU is not supported yet")
		}
	}
	if len(c.SecretEnv) > 0 || c.Start.Bootstrap != "" {
		return rejected(CodeNoReplicaSecret, "a replica with secrets or a bootstrap script is not supported yet")
	}
	if c.Image.Registry == nil || r.opts.Registries == nil {
		return nil
	}
	_, needed, err := r.opts.Registries.Login(ctx, *c.Image.Registry)
	if err != nil {
		return fmt.Errorf("read the credential of the registry %s: %w", c.Image.Registry, err)
	}
	if needed {
		return rejected(CodeNoReplicaRegistryKey, "a replica of an image that needs a registry credential is not supported yet")
	}
	return nil
}

// replicaPlan is resolve for the container of a replica.
func (r *Runtime) replicaPlan(c container.ContainerSpec) (plan, error) {
	var p plan
	for _, res := range c.Resources {
		if err := r.addSlot(&p, session.Slot{SlotName: res.SlotName, Quantity: res.Quantity}, 0); err != nil {
			return plan{}, err
		}
	}
	if c.SharedMem > 0 {
		p.addShmem(c.SharedMem)
	}
	if err := checkEnvironNames(c.Env); err != nil {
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

// replicaTemplate is the Pod template of the revision rev of the group.
func (r *Runtime) replicaTemplate(spec replicagroup.ReplicaGroupSpec, rev replicagroup.RevisionSpec) (corev1.PodTemplateSpec, error) {
	c := rev.Container
	p, err := r.replicaPlan(c)
	if err != nil {
		return corev1.PodTemplateSpec{}, err
	}
	if r.opts.EntrypointImage != "" && c.Start.Script == "" && c.Start.ImageCommand != nil && len(c.Start.ImageCommand) == 0 {
		return corev1.PodTemplateSpec{}, rejected(CodeNoImageCommand, "the image has no ENTRYPOINT and no CMD: give a startup command")
	}
	labels := replicaLabels(spec, c.Owner, KindReplica)
	labels[LabelRevision] = rev.Revision.String()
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
		Affinity: &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{
				MatchExpressions: []corev1.NodeSelectorRequirement{{Key: o.NodeLabelKey, Operator: corev1.NodeSelectorOpExists}},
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
	main := r.newContainer(p, r.replicaContent(c, p))
	if drain > 0 {
		main.Lifecycle = &corev1.Lifecycle{PreStop: &corev1.LifecycleHandler{Sleep: &corev1.SleepAction{Seconds: drain}}}
	}
	pod.Containers = []corev1.Container{main}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: pod}, nil
}

// replicaContent is the containerContent of a replica: the user environ is in the template as
// text, and the variables of a kernel and a session id are not set.
func (r *Runtime) replicaContent(c container.ContainerSpec, p plan) containerContent {
	var env []corev1.EnvVar
	var userNames []string
	for _, k := range slices.Sorted(maps.Keys(c.Env)) {
		if slices.Contains(kernelentrypoint.EnvNames(), k) {
			continue
		}
		userNames = append(userNames, k)
		env = append(env, corev1.EnvVar{Name: k, Value: literal(c.Env[k])})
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
