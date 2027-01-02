package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// ReplicaGroups is the runtime of the replica groups. Get it from Runtime.ReplicaGroups. A
// replica group is the Deployment `rg-<replica group id>`. Apply never writes its number of
// replicas, and Scale writes it through the `scale` subresource. The Pod template is replaced
// only when the Target differs from its revision.
//
// A cluster of several containers and auto scaling are rejected.
type ReplicaGroups struct{ rt *Runtime }

// ReplicaGroups is the runtime of the replica groups.
func (r *Runtime) ReplicaGroups() *ReplicaGroups { return &ReplicaGroups{rt: r} }

// Apply creates the Deployment of the group with no replica, or patches the one that exists, and
// makes the objects its replicas need.
func (g *ReplicaGroups) Apply(ctx context.Context, spec replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	return replicaGroupReply(g.rt.applyGroup(ctx, spec))
}

// Scale sets the number of replicas. A group with no Deployment is an error to retry.
func (g *ReplicaGroups) Scale(ctx context.Context, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error) {
	return replicaGroupReply(g.rt.scaleGroup(ctx, group, scale))
}

// Delete deletes the Deployment of the group. An absent group is success, and a Deployment of
// another maker is left. By their ownerReference the cluster deletes with it the ReplicaSets, the
// Pods (and with them their ResourceClaims), the Secrets and the ResourceClaimTemplates. No
// object is deleted directly. The pull Secret of a registry stays, as sessions share it, and so
// does the NetworkPolicy of the replicas of the namespace.
func (g *ReplicaGroups) Delete(ctx context.Context, group replicagroup.ReplicaGroupID) error {
	r := g.rt
	c := r.client.AppsV1().Deployments(r.opts.Namespace)
	cur, ok, err := find[*appsv1.Deployment](ctx, r.limit, c, deploymentName(group.String()))
	if err != nil || !ok || !ownDeployment(cur, group) {
		return err
	}
	propagation := metav1.DeletePropagationBackground
	opts := metav1.DeleteOptions{PropagationPolicy: &propagation, Preconditions: &metav1.Preconditions{UID: &cur.UID}}
	return remove(ctx, r.limit, drop(c, cur.Name).with(opts))
}

// Observe reports each group of groups from the cache. It fails with an error to retry until the
// cache is synchronized.
//
// An empty Revision of a group that is there means that the controller has not seen the latest
// spec yet, or that the Deployment is already gone, as while the group is deleted; Ready then is 0 and says nothing of the replicas. A nil Allocation of a replica means
// that it has no device or that its devices are not known yet. A nil EndedAt of a terminated
// replica means that the Pod does not tell when it ended.
func (g *ReplicaGroups) Observe(ctx context.Context, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	l, err := g.rt.cache.view()
	if err != nil {
		return nil, err
	}
	out := make([]replicagroup.ReplicaGroupReport, 0, len(groups))
	for _, group := range groups {
		rep, err := g.rt.groupReport(ctx, l, group)
		if err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, nil
}

// ConfirmAbsentReplicas returns the ids that are the UID of no replica Pod of the group, read
// from the kube API.
func (g *ReplicaGroups) ConfirmAbsentReplicas(ctx context.Context, group replicagroup.ReplicaGroupID, ids []string) ([]string, error) {
	r := g.rt
	pods, err := list[*corev1.PodList](ctx, r.limit, r.client.CoreV1().Pods(r.opts.Namespace), replicaSelector(group).String())
	if err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(pods.Items))
	for _, pod := range pods.Items {
		have[string(pod.UID)] = true
	}
	var out []string
	for _, id := range ids {
		if !have[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// ConfirmAbsentGroup reports whether the group has no Deployment of the runtime, no ReplicaSet
// and no replica Pod, read from the kube API.
func (g *ReplicaGroups) ConfirmAbsentGroup(ctx context.Context, group replicagroup.ReplicaGroupID) (bool, error) {
	r := g.rt
	d, ok, err := find[*appsv1.Deployment](ctx, r.limit, r.client.AppsV1().Deployments(r.opts.Namespace), deploymentName(group.String()))
	if err != nil || ok && ownDeployment(d, group) {
		return false, err
	}
	selector := replicaSelector(group).String()
	sets, err := list[*appsv1.ReplicaSetList](ctx, r.limit, r.client.AppsV1().ReplicaSets(r.opts.Namespace), selector)
	if err != nil || len(sets.Items) > 0 {
		return false, err
	}
	pods, err := list[*corev1.PodList](ctx, r.limit, r.client.CoreV1().Pods(r.opts.Namespace), selector)
	if err != nil {
		return false, err
	}
	return len(pods.Items) == 0, nil
}

// replicaGroupReply splits err into the reply of a replica group request and the error to retry.
func replicaGroupReply(err error) (replicagroup.Reply, error) {
	if err == nil {
		return replicagroup.Reply{}, nil
	}
	if r, ok := err.(*rejectedError); ok {
		return replicagroup.Reply{Rejected: true, Code: r.code, Message: r.message}, nil
	}
	return replicagroup.Reply{}, err
}

// ownDeployment reports whether the runtime made the Deployment for the group.
func ownDeployment(d *appsv1.Deployment, group replicagroup.ReplicaGroupID) bool {
	return hasLabels(d.Labels, map[string]string{
		LabelManaged: "true", LabelKind: KindDeployment, LabelReplicaGroup: group.String(),
	})
}

// targetOf is the revision of Target, checked for what the runtime applies.
func targetOf(spec replicagroup.ReplicaGroupSpec) (replicagroup.RevisionSpec, error) {
	var none replicagroup.RevisionSpec
	i := slices.IndexFunc(spec.Revisions, func(s replicagroup.RevisionSpec) bool { return s.Revision == spec.Target })
	if i < 0 {
		return none, rejected(CodeInvalid, "the revisions do not have the target")
	}
	rev := spec.Revisions[i]
	switch {
	case spec.MaxSurge < 0 || spec.MaxUnavailable < 0 || spec.MaxSurge == 0 && spec.MaxUnavailable == 0:
		return none, rejected(CodeInvalid, "max surge and max unavailable are 0 or more, and not both 0")
	case rev.Drain < 0:
		return none, rejected(CodeInvalid, "the drain time is negative")
	case rev.Cluster.Size > 1:
		return none, rejected(CodeNoMultiContainer, "a replica of several containers is not supported")
	}
	return rev, nil
}

func rollingUpdate(spec replicagroup.ReplicaGroupSpec) appsv1.DeploymentStrategy {
	surge, unavailable := intstr.FromInt32(spec.MaxSurge), intstr.FromInt32(spec.MaxUnavailable)
	return appsv1.DeploymentStrategy{
		Type:          appsv1.RollingUpdateDeploymentStrategyType,
		RollingUpdate: &appsv1.RollingUpdateDeployment{MaxSurge: &surge, MaxUnavailable: &unavailable},
	}
}

func sameStrategy(cur, want appsv1.DeploymentStrategy) bool {
	u, w := cur.RollingUpdate, want.RollingUpdate
	return cur.Type == want.Type && u != nil && u.MaxSurge != nil && u.MaxUnavailable != nil &&
		*u.MaxSurge == *w.MaxSurge && *u.MaxUnavailable == *w.MaxUnavailable
}

func (r *Runtime) applyGroup(ctx context.Context, spec replicagroup.ReplicaGroupSpec) error {
	rev, err := targetOf(spec)
	if err != nil {
		return err
	}
	c := r.client.AppsV1().Deployments(r.opts.Namespace)
	name := deploymentName(spec.Group.String())
	cur, ok, err := find[*appsv1.Deployment](ctx, r.limit, c, name)
	if err != nil {
		return err
	}
	if ok && !ownDeployment(cur, spec.Group) {
		return foreignObject(name)
	}
	if ok && cur.DeletionTimestamp != nil {
		return fmt.Errorf("the Deployment %s is being deleted", name)
	}
	applied := ok && cur.Spec.Template.Labels[LabelRevision] == spec.Target.String()
	if applied {
		if err := checkSecretNames(cur.Spec.Template.Spec, rev.Container.SecretEnv); err != nil {
			return err
		}
	}
	// A replica starts as inference, which has no default start: without a script it runs the
	// command of its image. The template of the applied revision is not written again, so a
	// group that runs is not refused when EntrypointImage is set later.
	if start := rev.Container.Start; !applied && r.opts.EntrypointImage != "" && start.Script == "" && len(start.ImageCommand) == 0 {
		return noImageCommand(start.ImageCommand)
	}
	// Every rejection comes before the first write.
	objects, err := r.groupObjects(ctx, spec, rev)
	if err != nil {
		return err
	}
	// A replica Pod never runs before its policy holds.
	if !r.opts.DisableNetworkIsolation {
		if err := r.ensureBasePolicies(ctx); err != nil {
			return err
		}
	}
	if !ok {
		// With no replica, no Pod runs before the objects are there.
		d, err := r.createGroup(ctx, spec, objects.template)
		if err != nil {
			return err
		}
		return r.ensureGroupObjects(ctx, d, objects)
	}
	// The objects of a new revision are there before the template refers to them.
	if err := r.ensureGroupObjects(ctx, cur, objects); err != nil {
		return err
	}
	patch := groupPatch{resourceVersion: cur.ResourceVersion, labels: map[string]string{}}
	if strategy := rollingUpdate(spec); !sameStrategy(cur.Spec.Strategy, strategy) {
		patch.strategy = &strategy
	}
	if !applied {
		patch.template = &objects.template
		for k, v := range replicaLabels(spec, rev.Container.Owner, KindDeployment) {
			if cur.Labels[k] != v {
				patch.labels[k] = v
			}
		}
	}
	if patch.strategy != nil || patch.template != nil {
		if err := r.patchGroup(ctx, name, patch); err != nil {
			return err
		}
	}
	// Until the controller has seen the template, it may still make the ReplicaSet of the one
	// before, so nothing is deleted.
	if patch.template != nil || cur.Status.ObservedGeneration < cur.Generation {
		return nil
	}
	return r.dropUnusedRevisions(ctx, spec)
}

// createGroup creates the Deployment with no replica and returns it.
func (r *Runtime) createGroup(ctx context.Context, spec replicagroup.ReplicaGroupSpec, template corev1.PodTemplateSpec) (*appsv1.Deployment, error) {
	var none int32
	d := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: deploymentName(spec.Group.String()), Namespace: r.opts.Namespace,
			Labels: maps.Clone(template.Labels),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &none,
			// The selector cannot be changed, so it has no revision.
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{LabelManaged: "true", LabelReplicaGroup: spec.Group.String()}},
			Template: template,
			Strategy: rollingUpdate(spec),
		},
	}
	d.Labels[LabelKind] = KindDeployment
	delete(d.Labels, LabelRevision)
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := r.client.AppsV1().Deployments(r.opts.Namespace).Create(ctx, d, metav1.CreateOptions{})
	if err != nil {
		return nil, classifyCreate(err)
	}
	return out, nil
}

// groupPatch is what an apply changes of a Deployment; a nil field is left.
type groupPatch struct {
	resourceVersion string
	template        *corev1.PodTemplateSpec
	strategy        *appsv1.DeploymentStrategy
	labels          map[string]string
}

// patchOp is an operation of a JSON patch.
type patchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

// body is the JSON patch. `add` replaces a member that exists, and the resourceVersion makes the
// patch of a Deployment that changed since the read, or of another one of the name, a conflict, an
// error to retry.
func (p groupPatch) body() ([]byte, error) {
	version, err := json.Marshal(p.resourceVersion)
	if err != nil {
		return nil, fmt.Errorf("encode the resourceVersion: %w", err)
	}
	ops := []patchOp{{Op: "add", Path: "/metadata/resourceVersion", Value: version}}
	if p.template != nil {
		b, err := json.Marshal(p.template)
		if err != nil {
			return nil, fmt.Errorf("encode the template: %w", err)
		}
		ops = append(ops, patchOp{Op: "add", Path: "/spec/template", Value: b})
	}
	if p.strategy != nil {
		b, err := json.Marshal(p.strategy)
		if err != nil {
			return nil, fmt.Errorf("encode the strategy: %w", err)
		}
		ops = append(ops, patchOp{Op: "add", Path: "/spec/strategy", Value: b})
	}
	for _, k := range slices.Sorted(maps.Keys(p.labels)) {
		b, err := json.Marshal(p.labels[k])
		if err != nil {
			return nil, fmt.Errorf("encode the label %s: %w", k, err)
		}
		// `/` is `~1` in a JSON pointer.
		ops = append(ops, patchOp{Op: "add", Path: "/metadata/labels/" + strings.ReplaceAll(k, "/", "~1"), Value: b})
	}
	b, err := json.Marshal(ops)
	if err != nil {
		return nil, fmt.Errorf("encode the patch: %w", err)
	}
	return b, nil
}

func (r *Runtime) patchGroup(ctx context.Context, name string, p groupPatch) error {
	body, err := p.body()
	if err != nil {
		return fmt.Errorf("encode the patch of the Deployment %s: %w", name, err)
	}
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := r.client.AppsV1().Deployments(r.opts.Namespace).Patch(ctx, name, types.JSONPatchType, body, metav1.PatchOptions{}); err != nil {
		return classify(err)
	}
	return nil
}

func (r *Runtime) scaleGroup(ctx context.Context, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) error {
	switch {
	case (scale.Fixed == nil) == (scale.Auto == nil):
		return rejected(CodeInvalid, "a scale has one of a fixed number and auto scaling")
	case scale.Auto != nil:
		return rejected(CodeNoAutoScale, "auto scaling is not supported")
	case scale.Fixed.Replicas < 0:
		return rejected(CodeInvalid, "the number of replicas is negative")
	case len(scale.Fixed.Slots) > 0:
		return rejected(CodeInvalid, "the environment chooses the nodes, so a scale has no slot")
	}
	c := r.client.AppsV1().Deployments(r.opts.Namespace)
	name := deploymentName(group.String())
	cur, ok, err := find[*appsv1.Deployment](ctx, r.limit, c, name)
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("the Deployment %s does not exist yet", name)
	case !ownDeployment(cur, group):
		return foreignObject(name)
	case cur.DeletionTimestamp != nil:
		return fmt.Errorf("the Deployment %s is being deleted", name)
	case cur.Spec.Replicas != nil && *cur.Spec.Replicas == scale.Fixed.Replicas:
		return nil
	}
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	// The UID makes the write to another Deployment of the name a conflict, an error to retry. A
	// resourceVersion would also conflict with every update of the status.
	want := &autoscalingv1.Scale{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: r.opts.Namespace, UID: cur.UID},
		Spec:       autoscalingv1.ScaleSpec{Replicas: scale.Fixed.Replicas},
	}
	if _, err := c.UpdateScale(ctx, name, want, metav1.UpdateOptions{}); err != nil {
		return classify(err)
	}
	return nil
}
