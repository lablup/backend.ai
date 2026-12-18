package kubernetes

import (
	"context"
	"errors"
	"fmt"

	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// The NetworkPolicies of the namespace that every kernel Pod has: the first denies every
// ingress, the second lets the Pods of Envoy Gateway connect.
const (
	denyPolicyName    = "bai-kernel-deny"
	gatewayPolicyName = "bai-kernel-gateway"
	// namespaceNameLabel is the label Kubernetes puts on every namespace with its name.
	namespaceNameLabel = "kubernetes.io/metadata.name"
)

// policyLabels are the labels of a NetworkPolicy of the runtime.
func policyLabels(network string) map[string]string {
	l := map[string]string{LabelManaged: "true", LabelKind: KindPolicy}
	if network != "" {
		l[LabelNetwork] = network
	}
	return l
}

// kernelPods selects the Pods of the kernels.
func kernelPods() metav1.LabelSelector {
	return metav1.LabelSelector{MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindPod}}
}

// basePolicies are the NetworkPolicies of the kernel Pods of the namespace: a kernel Pod accepts
// no connection but those of Envoy Gateway, and those another policy allows.
func (r *Runtime) basePolicies() ([]*networkingv1.NetworkPolicy, error) {
	deny := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: denyPolicyName, Namespace: r.opts.Namespace, Labels: policyLabels("")},
		Spec:       networkingv1.NetworkPolicySpec{PodSelector: kernelPods(), PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress}},
	}
	gateway := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: gatewayPolicyName, Namespace: r.opts.Namespace, Labels: policyLabels("")},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: kernelPods(),
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{
				NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{namespaceNameLabel: r.opts.GatewayNamespace}},
			}}}},
		},
	}
	var out []*networkingv1.NetworkPolicy
	for _, p := range []*networkingv1.NetworkPolicy{deny, gateway} {
		p, err := stamp(p)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// networkPolicy is the NetworkPolicy of a network: its Pods accept the connections of the Pods of
// the network, and for the scope project of the other kernel Pods of its project.
func (r *Runtime) networkPolicy(req network.Request) (*networkingv1.NetworkPolicy, error) {
	switch req.AllowedScope {
	case network.AllowedIsolated, "":
		return r.policyOfNetwork(req.ID.String(), "")
	case network.AllowedProject:
		if req.ProjectID.IsZero() {
			return nil, rejected(CodeInvalid, "the network of the scope project has no project")
		}
		return r.policyOfNetwork(req.ID.String(), req.ProjectID.String())
	}
	return nil, rejected(CodeInvalid, fmt.Sprintf("the allowed scope %q of the network is not isolated or project", string(req.AllowedScope)))
}

// policyOfNetwork is the NetworkPolicy of the network id; a project id adds the kernel Pods of
// that project as peers.
func (r *Runtime) policyOfNetwork(id, project string) (*networkingv1.NetworkPolicy, error) {
	peers := []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{MatchLabels: map[string]string{LabelNetwork: id}}}}
	if project != "" {
		peers = append(peers, networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindPod, LabelProject: project},
		}})
	}
	pods := kernelPods()
	pods.MatchLabels[LabelNetwork] = id
	policy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: policyName(id), Namespace: r.opts.Namespace, Labels: policyLabels(id)},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: pods,
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress:     []networkingv1.NetworkPolicyIngressRule{{From: peers}},
		},
	}
	return stamp(policy)
}

// sessionPolicy is the NetworkPolicy of a session of several kernels: its kernel Pods accept the
// connections of each other.
func (r *Runtime) sessionPolicy(session string) (*networkingv1.NetworkPolicy, error) {
	pods := kernelPods()
	pods.MatchLabels[LabelSession] = session
	policy := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: sessionPolicyName(session), Namespace: r.opts.Namespace, Labels: policyLabels("")},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: pods,
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{
				PodSelector: &metav1.LabelSelector{MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindPod, LabelSession: session}},
			}}}},
		},
	}
	return stamp(policy)
}

// syncPolicies makes the base policies of the namespace, or, for a runtime with the network
// isolation off, deletes every NetworkPolicy the runtime made.
func (r *Runtime) syncPolicies(ctx context.Context) error {
	if r.opts.DisableNetworkIsolation {
		return r.dropPolicies(ctx)
	}
	return r.ensureBasePolicies(ctx)
}

// ensureBasePolicies makes the base policies of the namespace. While the deny policy is absent
// (the isolation was turned on, or the runtime was upgraded), it first makes the isolated policy
// of every network that exists, so that the members of a network keep connecting when the deny
// policy takes effect; the repair of the network sets the policy of its scope later.
func (r *Runtime) ensureBasePolicies(ctx context.Context) error {
	policies, err := r.basePolicies()
	if err != nil {
		return err
	}
	_, denied, err := r.policyOf(ctx, denyPolicyName)
	if err != nil {
		return err
	}
	if !denied {
		if err := r.seedNetworkPolicies(ctx); err != nil {
			return err
		}
	}
	for _, p := range policies {
		if err := r.ensurePolicy(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// seedNetworkPolicies makes the isolated policy of each network that has a Service and no policy.
func (r *Runtime) seedNetworkPolicies(ctx context.Context) error {
	ids, err := r.networkIDs(ctx)
	if err != nil {
		return err
	}
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	for _, id := range ids {
		p, err := r.policyOfNetwork(id, "")
		if err != nil {
			return err
		}
		if _, _, err := obtain(ctx, r.limit, c, p); err != nil {
			return policyForbidden(err)
		}
	}
	return nil
}

// networkIDs returns the ids of the networks that have a Service, from the cache or, before it
// has synchronized, from the kube API.
func (r *Runtime) networkIDs(ctx context.Context) ([]string, error) {
	if l, err := r.cache.view(); err == nil {
		return l.networkNames(r.opts.Namespace)
	}
	return r.listNetworkIDs(ctx)
}

// listNetworkIDs lists the Services of the networks. A missing namespace is a rejection, as for a create.
func (r *Runtime) listNetworkIDs(ctx context.Context) ([]string, error) {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	svcs, err := r.client.CoreV1().Services(r.opts.Namespace).List(ctx, metav1.ListOptions{LabelSelector: managedSelector + "," + LabelKind + "=" + KindNetwork})
	if err != nil {
		return nil, classifyCreate(err)
	}
	out := make([]string, 0, len(svcs.Items))
	for _, s := range svcs.Items {
		out = append(out, s.Labels[LabelNetwork])
	}
	return out, nil
}

// policyOf reads the NetworkPolicy from the cache, or from the kube API before the cache has
// synchronized. ok is false when it is absent.
func (r *Runtime) policyOf(ctx context.Context, name string) (*networkingv1.NetworkPolicy, bool, error) {
	if l, err := r.cache.view(); err == nil {
		p, err := l.policies.NetworkPolicies(r.opts.Namespace).Get(name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("read the NetworkPolicy %s: %w", name, err)
		}
		return p, true, nil
	}
	p, ok, err := find(ctx, r.limit, r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace), name)
	return p, ok, policyForbidden(err)
}

// ensurePolicy makes the NetworkPolicy what is wanted. It does nothing, and calls no kube API,
// for a policy the cache holds with the same hash.
func (r *Runtime) ensurePolicy(ctx context.Context, want *networkingv1.NetworkPolicy) error {
	cur, ok, err := r.policyOf(ctx, want.Name)
	if err != nil {
		return err
	}
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	switch {
	case !ok:
		err = upsert(ctx, r.limit, c, want)
	case cur.Annotations[AnnotationHash] == want.Annotations[AnnotationHash]:
		return nil
	default:
		want.ResourceVersion = cur.ResourceVersion
		err = replace(ctx, r.limit, c, want)
	}
	return policyForbidden(err)
}

// policyForbidden names the cause of a refused NetworkPolicy request.
func policyForbidden(err error) error {
	if r, ok := err.(*rejectedError); ok && r.code == CodeForbidden {
		return rejected(CodeForbidden, "the NetworkPolicy request is forbidden: grant the networkpolicies rule of deploy/k8s/rbac.yaml to the Manager worker, or turn the network isolation of the execution environment off: "+r.message)
	}
	return err
}

// dropPolicies deletes the NetworkPolicies the runtime made, those of the networks too.
func (r *Runtime) dropPolicies(ctx context.Context) error {
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	list, err := list[*networkingv1.NetworkPolicyList](ctx, r.limit, c, managedSelector+","+LabelKind+"="+KindPolicy)
	if err != nil {
		return fmt.Errorf("list the NetworkPolicies: %w", err)
	}
	var errs []error
	for _, p := range list.Items {
		if err := remove(ctx, r.limit, drop(c, p.Name)); err != nil {
			errs = append(errs, fmt.Errorf("delete the NetworkPolicy %s: %w", p.Name, err))
		}
	}
	return errors.Join(errs...)
}

// convergePolicy makes the NetworkPolicy of the network. A runtime with the isolation off makes none.
func (r *Runtime) convergePolicy(ctx context.Context, req network.Request) error {
	if r.opts.DisableNetworkIsolation {
		return nil
	}
	policy, err := r.networkPolicy(req)
	if err != nil {
		return err
	}
	return r.ensurePolicy(ctx, policy)
}

// ensureSessionPolicy makes the NetworkPolicy of a session of several kernels, which the kernels
// of the session need to connect to each other. A runtime with the isolation off makes none.
func (r *Runtime) ensureSessionPolicy(ctx context.Context, req session.KernelRequest) error {
	if r.opts.DisableNetworkIsolation || req.ClusterSize < 2 {
		return nil
	}
	policy, err := r.sessionPolicy(req.SessionID.String())
	if err != nil {
		return err
	}
	return r.ensurePolicy(ctx, policy)
}
