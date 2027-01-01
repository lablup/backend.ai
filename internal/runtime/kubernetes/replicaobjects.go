package kubernetes

import (
	"context"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// groupObjects are the Pod template of the Target and the objects the replicas of a group need.
// The Deployment owns all but the pull Secret. The objects of a revision that left the spec stay
// until the group is deleted.
type groupObjects struct {
	template corev1.PodTemplateSpec
	// pull is nil for a registry with no credential.
	pull *corev1.Secret
	// policy is nil with the network isolation off.
	policy *networkingv1.NetworkPolicy
	// claim is nil for a replica with no GPU.
	claim *resourcev1.ResourceClaimTemplate
	// secrets are those of the revisions with secrets: SecretEnv applies from the next
	// container, also one of an earlier revision.
	secrets []*corev1.Secret
}

// groupObjects builds the objects of the spec, where rev is its Target. It writes nothing.
func (r *Runtime) groupObjects(ctx context.Context, spec replicagroup.ReplicaGroupSpec, rev replicagroup.RevisionSpec) (groupObjects, error) {
	var none, out groupObjects
	p, err := r.replicaPlan(rev.Container)
	if err != nil {
		return none, err
	}
	auth, hasPull, err := r.registryAuth(ctx, rev.Container.Image.Registry)
	if err != nil {
		return none, err
	}
	if hasPull {
		if out.pull, err = pullSecretObject(r.opts.Namespace, rev.Container.Image.Registry.String(), auth); err != nil {
			return none, err
		}
	}
	if out.template, err = r.replicaTemplate(spec, templateContent{revision: rev, plan: p, hasPull: hasPull}); err != nil {
		return none, err
	}
	if !r.opts.DisableNetworkIsolation {
		if out.policy, err = r.replicaPolicy(spec.Group.String()); err != nil {
			return none, err
		}
	}
	if len(p.devices) > 0 {
		if out.claim, err = r.claimTemplate(spec, rev, p); err != nil {
			return none, err
		}
	}
	for _, s := range spec.Revisions {
		if len(s.Container.SecretEnv) == 0 && s.Container.Start.Bootstrap == "" {
			continue
		}
		secret, err := r.replicaSecret(spec, s)
		if err != nil {
			return none, err
		}
		out.secrets = append(out.secrets, secret)
	}
	return out, nil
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
	// The owner is set after the hash and is not in it.
	if o.policy != nil {
		o.policy.OwnerReferences = owners
		if err := converge(ctx, r.limit, r.client.NetworkingV1().NetworkPolicies(ns), o.policy); err != nil {
			return policyForbidden(err)
		}
	}
	secrets := r.client.CoreV1().Secrets(ns)
	if o.pull != nil {
		if err := converge(ctx, r.limit, secrets, o.pull); err != nil {
			return err
		}
	}
	for _, s := range o.secrets {
		s.OwnerReferences = owners
		if err := converge(ctx, r.limit, secrets, s); err != nil {
			return err
		}
	}
	if o.claim == nil {
		return nil
	}
	o.claim.OwnerReferences = owners
	return r.ensureClaimTemplate(ctx, o.claim)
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
