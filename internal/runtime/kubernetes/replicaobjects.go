package kubernetes

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// groupObjects are the Pod template of the Target and the objects the replicas of the revisions
// of the spec need. The Deployment owns all but the pull Secrets.
type groupObjects struct {
	template corev1.PodTemplateSpec
	// pulls are those of the registries with a credential.
	pulls []*corev1.Secret
	// claims are those of the revisions with a GPU.
	claims []*resourcev1.ResourceClaimTemplate
	// secrets has one for each revision, also with no data: SecretEnv applies from the next
	// container, also when every value was taken out of it.
	secrets []*corev1.Secret
}

// groupObjects builds the objects of the spec, where target is the revision of its Target. It
// writes nothing. Only Target is rejected: an earlier revision the options of now refuse gets no
// object, so that a revision without the problem can replace it. Its mounts are not checked.
func (r *Runtime) groupObjects(ctx context.Context, spec replicagroup.ReplicaGroupSpec, target replicagroup.RevisionSpec) (groupObjects, error) {
	var none, out groupObjects
	for _, rev := range spec.Revisions {
		isTarget := rev.Revision == target.Revision
		planOf := r.resourcePlan
		if isTarget {
			planOf = r.replicaPlan
		}
		p, err := planOf(rev.Container)
		var objects revisionObjects
		if err == nil {
			objects, err = r.revisionObjects(ctx, spec, revisionPlan{revision: rev, plan: p})
		}
		if refusal, ok := err.(*rejectedError); ok && !isTarget {
			slog.Warn("skip the objects of an earlier revision of a replica group", "group", spec.Group.String(),
				"revision", rev.Revision.String(), "code", refusal.code, "reason", refusal.message)
			continue
		}
		if err != nil {
			return none, err
		}
		if objects.pull != nil {
			out.pulls = append(out.pulls, objects.pull)
		}
		if objects.claim != nil {
			out.claims = append(out.claims, objects.claim)
		}
		out.secrets = append(out.secrets, objects.secret)
		if isTarget {
			if out.template, err = r.replicaTemplate(spec, templateContent{revision: rev, plan: p}); err != nil {
				return none, err
			}
		}
	}
	return out, nil
}

// revisionPlan is a revision and its plan.
type revisionPlan struct {
	revision replicagroup.RevisionSpec
	plan     plan
}

// revisionObjects are the objects of one revision. pull and claim are nil for none.
type revisionObjects struct {
	pull   *corev1.Secret
	claim  *resourcev1.ResourceClaimTemplate
	secret *corev1.Secret
}

func (r *Runtime) revisionObjects(ctx context.Context, spec replicagroup.ReplicaGroupSpec, t revisionPlan) (revisionObjects, error) {
	var none, out revisionObjects
	var err error
	if len(t.plan.devices) > 0 {
		if out.claim, err = r.claimTemplate(spec, t.revision, t.plan); err != nil {
			return none, err
		}
	}
	if out.secret, err = r.replicaSecret(spec, t.revision); err != nil {
		return none, err
	}
	registry := t.revision.Container.Image.Registry
	auth, hasPull, err := r.registryAuth(ctx, registry)
	if err != nil {
		return none, err
	}
	if hasPull {
		if out.pull, err = pullSecretObject(r.opts.Namespace, registry.String(), auth); err != nil {
			return none, err
		}
	}
	return out, nil
}

// checkSecretNames rejects a name of SecretEnv that the template of the applied revision does not
// refer to: its containers would never get it. The reason has the names and no value.
func checkSecretNames(template corev1.PodSpec, secretEnv map[string]string) error {
	referred := map[string]bool{}
	for _, c := range template.Containers {
		for _, v := range c.Env {
			if v.ValueFrom != nil && v.ValueFrom.SecretKeyRef != nil {
				referred[v.Name] = true
			}
		}
	}
	var added []string
	for _, k := range slices.Sorted(maps.Keys(secretEnv)) {
		if !referred[k] && !slices.Contains(kernelentrypoint.EnvNames(), k) {
			added = append(added, k)
		}
	}
	if len(added) == 0 {
		return nil
	}
	return rejected(CodeSpecConflict, "a new name in SecretEnv needs a new revision: "+strings.Join(added, ", "))
}

// revisionLabels are the labels of an object of one revision of a group.
func revisionLabels(spec replicagroup.ReplicaGroupSpec, rev replicagroup.RevisionSpec, kind string) map[string]string {
	return map[string]string{
		LabelManaged: "true", LabelKind: kind,
		LabelReplicaGroup: spec.Group.String(), LabelRevision: rev.Revision.String(),
	}
}

// replicaSecret is the Secret of a revision: the secret environ and the bootstrap script. It is
// not immutable, as SecretEnv changes apart from the revision.
func (r *Runtime) replicaSecret(spec replicagroup.ReplicaGroupSpec, rev replicagroup.RevisionSpec) (*corev1.Secret, error) {
	c := rev.Container
	if err := checkEnvironNames(c.SecretEnv); err != nil {
		return nil, err
	}
	data := make(map[string][]byte, len(c.SecretEnv)+1)
	for k, v := range c.SecretEnv {
		data[k] = []byte(v)
	}
	if c.Start.Bootstrap != "" {
		data[bootstrapKey] = []byte(c.Start.Bootstrap)
	}
	return stamp(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name: replicaSecretName(spec.Group.String(), rev.Revision.String()), Namespace: r.opts.Namespace,
			Labels: revisionLabels(spec, rev, KindReplicaSecret),
		},
		Data: data,
	})
}

// claimTemplate is the ResourceClaimTemplate of a revision: the cluster makes one ResourceClaim
// of it for each replica.
func (r *Runtime) claimTemplate(spec replicagroup.ReplicaGroupSpec, rev replicagroup.RevisionSpec, p plan) (*resourcev1.ResourceClaimTemplate, error) {
	claim, err := r.replicaClaimSpec(rev.Container.Devices, p)
	if err != nil {
		return nil, err
	}
	labels := revisionLabels(spec, rev, KindClaimTemplate)
	return stamp(&resourcev1.ResourceClaimTemplate{
		ObjectMeta: metav1.ObjectMeta{
			Name: claimTemplateName(spec.Group.String(), rev.Revision.String()), Namespace: r.opts.Namespace, Labels: labels,
		},
		Spec: resourcev1.ResourceClaimTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{
				LabelManaged: "true", LabelReplicaGroup: spec.Group.String(), LabelRevision: rev.Revision.String(),
			}},
			Spec: claim,
		},
	})
}

// ensureGroupObjects creates the objects that are absent and updates those that changed. It
// writes nothing when every one is as wanted.
func (r *Runtime) ensureGroupObjects(ctx context.Context, owner *appsv1.Deployment, o groupObjects) error {
	ns := r.opts.Namespace
	owners := []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: owner.Name, UID: owner.UID}}
	secrets := r.client.CoreV1().Secrets(ns)
	for _, s := range o.pulls {
		if err := converge(ctx, r.limit, secrets, s); err != nil {
			return err
		}
	}
	// The owner is set after the hash and is not in it.
	for _, s := range o.secrets {
		s.OwnerReferences = owners
		if err := r.ensureReplicaSecret(ctx, s); err != nil {
			return err
		}
	}
	for _, claim := range o.claims {
		claim.OwnerReferences = owners
		if err := r.ensureClaimTemplate(ctx, claim); err != nil {
			return err
		}
	}
	return nil
}

// ensureReplicaSecret is converge, but a Secret with no data is not created: one that exists
// is emptied.
func (r *Runtime) ensureReplicaSecret(ctx context.Context, want *corev1.Secret) error {
	c := r.client.CoreV1().Secrets(r.opts.Namespace)
	if len(want.Data) == 0 {
		_, ok, err := find[*corev1.Secret](ctx, r.limit, c, want.Name)
		if err != nil || !ok {
			return err
		}
	}
	return converge(ctx, r.limit, c, want)
}

// ensureClaimTemplate creates the template. The spec of a template cannot be changed, so one of
// the same owner is left. One of an earlier Deployment of the name is made again.
func (r *Runtime) ensureClaimTemplate(ctx context.Context, want *resourcev1.ResourceClaimTemplate) error {
	c := r.client.ResourceV1().ResourceClaimTemplates(r.opts.Namespace)
	cur, ok, err := find[*resourcev1.ResourceClaimTemplate](ctx, r.limit, c, want.Name)
	switch {
	case err != nil:
		return err
	case !ok:
		return add(ctx, r.limit, c, want)
	case !hasLabels(cur.Labels, want.Labels):
		return foreignObject(want.Name)
	case sameOwners(cur, want):
		return nil
	}
	if err := remove(ctx, r.limit, drop(c, want.Name)); err != nil {
		return err
	}
	return add(ctx, r.limit, c, want)
}

// converge makes the object what is wanted. It reads first, so an object with the hash and the
// owners of the wanted one gets no write.
func converge[T metav1.Object, C updater[T]](ctx context.Context, l limiter, c C, want T) error {
	cur, ok, err := find[T](ctx, l, c, want.GetName())
	switch {
	case err != nil:
		return err
	case !ok:
		return add(ctx, l, c, want)
	case !hasLabels(cur.GetLabels(), want.GetLabels()):
		return foreignObject(want.GetName())
	case cur.GetAnnotations()[AnnotationHash] == want.GetAnnotations()[AnnotationHash] && sameOwners(cur, want):
		return nil
	}
	want.SetResourceVersion(cur.GetResourceVersion())
	return replace(ctx, l, c, want)
}

func sameOwners(cur, want metav1.Object) bool {
	return slices.EqualFunc(cur.GetOwnerReferences(), want.GetOwnerReferences(), func(a, b metav1.OwnerReference) bool {
		return equality.Semantic.DeepEqual(a, b)
	})
}

// dropUnusedRevisions deletes the Secrets and ResourceClaimTemplates of the revisions that are
// not in the spec, have no Pod and have no ReplicaSet that wants one. It reads the kube API, not
// the cache. The others are left for a later apply or for the deletion of the group.
func (r *Runtime) dropUnusedRevisions(ctx context.Context, spec replicagroup.ReplicaGroupSpec) error {
	ns := r.opts.Namespace
	group := managedSelector + "," + LabelReplicaGroup + "=" + spec.Group.String()
	secretClient := r.opts.MetadataClient.Resource(secretsResource()).Namespace(ns)
	secrets, err := list[*metav1.PartialObjectMetadataList](ctx, r.limit, secretClient, group+","+LabelKind+"="+KindReplicaSecret)
	if err != nil {
		return err
	}
	claimClient := r.client.ResourceV1().ResourceClaimTemplates(ns)
	claims, err := list[*resourcev1.ResourceClaimTemplateList](ctx, r.limit, claimClient, group+","+LabelKind+"="+KindClaimTemplate)
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, rev := range spec.Revisions {
		kept[rev.Revision.String()] = true
	}
	var staleSecrets, staleClaims []metav1.Object
	for i := range secrets.Items {
		if !kept[secrets.Items[i].Labels[LabelRevision]] {
			staleSecrets = append(staleSecrets, &secrets.Items[i])
		}
	}
	for i := range claims.Items {
		if !kept[claims.Items[i].Labels[LabelRevision]] {
			staleClaims = append(staleClaims, &claims.Items[i])
		}
	}
	if len(staleSecrets) == 0 && len(staleClaims) == 0 {
		return nil
	}
	used, err := r.usedRevisions(ctx, group)
	if err != nil {
		return err
	}
	for _, s := range staleSecrets {
		if !used[s.GetLabels()[LabelRevision]] {
			if err := remove(ctx, r.limit, drop(r.client.CoreV1().Secrets(ns), s.GetName())); err != nil {
				return err
			}
		}
	}
	for _, c := range staleClaims {
		if !used[c.GetLabels()[LabelRevision]] {
			if err := remove(ctx, r.limit, drop(claimClient, c.GetName())); err != nil {
				return err
			}
		}
	}
	return nil
}

// usedRevisions are the revisions of the group that have a Pod or a ReplicaSet that wants one.
func (r *Runtime) usedRevisions(ctx context.Context, group string) (map[string]bool, error) {
	ns := r.opts.Namespace
	sets, err := list[*appsv1.ReplicaSetList](ctx, r.limit, r.client.AppsV1().ReplicaSets(ns), group)
	if err != nil {
		return nil, err
	}
	pods, err := list[*corev1.PodList](ctx, r.limit, r.client.CoreV1().Pods(ns), group)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, s := range sets.Items {
		// An absent number is 1.
		if s.Spec.Replicas == nil || *s.Spec.Replicas > 0 {
			used[s.Labels[LabelRevision]] = true
		}
	}
	for _, p := range pods.Items {
		used[p.Labels[LabelRevision]] = true
	}
	return used, nil
}
