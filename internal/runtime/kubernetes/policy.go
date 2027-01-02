package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"maps"

	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// The NetworkPolicies of the namespace. Every kernel Pod has the first two: the first denies
// every ingress, the second lets the Pods of Envoy Gateway connect. Every replica Pod has the
// third. The fourth lets the Pods of the Collector connect to both, to read the metrics of the
// applications.
const (
	denyPolicyName      = "bai-kernel-deny"
	gatewayPolicyName   = "bai-kernel-gateway"
	replicaPolicyName   = "bai-replica-gateway"
	collectorPolicyName = "bai-collector"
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

// sessionPolicyLabels are the labels of the NetworkPolicy of a session.
func sessionPolicyLabels(session string) map[string]string {
	l := policyLabels("")
	l[LabelSession] = session
	return l
}

// kernelPods selects the Pods of the kernels.
func kernelPods() metav1.LabelSelector {
	return metav1.LabelSelector{MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindPod}}
}

// basePolicies are the NetworkPolicies of the kernel and replica Pods of the namespace: such a
// Pod accepts no connection but those of Envoy Gateway and of the Collector, and those another
// policy allows.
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
			Ingress:     r.gatewayIngress(),
		},
	}
	replica := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: replicaPolicyName, Namespace: r.opts.Namespace, Labels: policyLabels("")},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindReplica}},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress:     r.gatewayIngress(),
		},
	}
	collector := &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: collectorPolicyName, Namespace: r.opts.Namespace, Labels: policyLabels("")},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{LabelManaged: "true"},
				MatchExpressions: []metav1.LabelSelectorRequirement{{
					Key: LabelKind, Operator: metav1.LabelSelectorOpIn, Values: []string{KindPod, KindReplica},
				}},
			},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			// One peer: the Pods of the labels in the namespace, not either.
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{
				NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{namespaceNameLabel: r.opts.CollectorNamespace}},
				PodSelector:       &metav1.LabelSelector{MatchLabels: maps.Clone(r.opts.CollectorPodLabels)},
			}}}},
		},
	}
	var out []*networkingv1.NetworkPolicy
	for _, p := range []*networkingv1.NetworkPolicy{deny, gateway, replica, collector} {
		p, err := stamp(p)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// gatewayIngress lets the Pods of Envoy Gateway connect.
func (r *Runtime) gatewayIngress() []networkingv1.NetworkPolicyIngressRule {
	return []networkingv1.NetworkPolicyIngressRule{{From: []networkingv1.NetworkPolicyPeer{{
		NamespaceSelector: &metav1.LabelSelector{MatchLabels: map[string]string{namespaceNameLabel: r.opts.GatewayNamespace}},
	}}}}
}

// networkPolicy is the NetworkPolicy of a network: its Pods accept the connections of the Pods of
// the network, and for the scope project of the other kernel and replica Pods of its project.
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

// policyOfNetwork is the NetworkPolicy of the network id; a project id adds the kernel and
// replica Pods of that project as peers.
func (r *Runtime) policyOfNetwork(id, project string) (*networkingv1.NetworkPolicy, error) {
	peers := []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{MatchLabels: map[string]string{LabelNetwork: id}}}}
	if project != "" {
		peers = append(peers, networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{LabelManaged: "true", LabelProject: project},
			MatchExpressions: []metav1.LabelSelectorRequirement{{
				Key: LabelKind, Operator: metav1.LabelSelectorOpIn, Values: []string{KindPod, KindReplica},
			}},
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
		ObjectMeta: metav1.ObjectMeta{Name: sessionPolicyName(session), Namespace: r.opts.Namespace, Labels: sessionPolicyLabels(session)},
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
// isolation off, deletes every NetworkPolicy the runtime made. It takes and returns the idle
// session policies, see syncSessionPolicies.
func (r *Runtime) syncPolicies(ctx context.Context, idle map[string]bool) (map[string]bool, error) {
	if r.opts.DisableNetworkIsolation {
		return nil, r.dropPolicies(ctx)
	}
	if err := r.ensureBasePolicies(ctx); err != nil {
		return idle, err
	}
	return r.syncSessionPolicies(ctx, idle)
}

// syncSessionPolicies reads the cache: it deletes the policy of a session that two syncs in a row
// found with no kernel, unless a kernel of the session has an environ Secret (the preparation of
// the main kernel makes the policy before any Pod), and makes the policy of a session of several
// kernels that has none. It makes no request for a session whose kernels the cache holds. last are
// the policies the sync before found with no kernel, and it returns those of this one.
func (r *Runtime) syncSessionPolicies(ctx context.Context, last map[string]bool) (map[string]bool, error) {
	l, err := r.cache.view()
	if err != nil || l.policies == nil {
		return last, nil
	}
	ns := r.opts.Namespace
	sessions, err := l.kernelsOfSessions(ns)
	if err != nil {
		return last, err
	}
	have, err := l.policies.NetworkPolicies(ns).List(labels.Everything())
	if err != nil {
		return last, fmt.Errorf("list the NetworkPolicies: %w", err)
	}
	var errs []error
	held := map[string]bool{}
	idle := map[string]bool{}
	for _, p := range have {
		s := p.Labels[LabelSession]
		if s == "" {
			continue
		}
		held[s] = true
		if sessions[s] > 0 {
			continue
		}
		if !last[p.Name] {
			idle[p.Name] = true
			continue
		}
		prepared, err := r.sessionHasEnviron(ctx, s)
		if err != nil || prepared {
			idle[p.Name] = true
			if err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := r.deleteIdlePolicy(ctx, p); err != nil {
			idle[p.Name] = true
			errs = append(errs, err)
		}
	}
	for s, n := range sessions {
		if n < 2 || held[s] {
			continue
		}
		p, err := r.sessionPolicy(s)
		if err != nil {
			return idle, err
		}
		if err := r.ensurePolicy(ctx, p); err != nil {
			errs = append(errs, err)
		}
	}
	return idle, errors.Join(errs...)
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
	if !denied && !r.seeded.Load() {
		if err := r.seedPolicies(ctx); err != nil {
			return err
		}
		r.seeded.Store(true)
	}
	for _, p := range policies {
		if err := r.ensurePolicy(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// seedPolicies makes the policies that the kernels that run need before the deny policy exists:
// the isolated policy of each network that has a Service, and the policy of each session of
// several kernels.
func (r *Runtime) seedPolicies(ctx context.Context) error {
	sessions, err := r.sessionKernels(ctx)
	if err != nil {
		return err
	}
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	for s, n := range sessions {
		if n < 2 {
			continue
		}
		p, err := r.sessionPolicy(s)
		if err != nil {
			return err
		}
		if _, _, err := obtain(ctx, r.limit, c, p); err != nil {
			return policyForbidden(err)
		}
	}
	return r.seedNetworkPolicies(ctx)
}

// sessionKernels counts the kernels of each session, from the cache or, before it has
// synchronized, from the kube API.
func (r *Runtime) sessionKernels(ctx context.Context) (map[string]int, error) {
	if l, err := r.cache.view(); err == nil {
		return l.kernelsOfSessions(r.opts.Namespace)
	}
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	pods, err := r.client.CoreV1().Pods(r.opts.Namespace).List(ctx, metav1.ListOptions{LabelSelector: managedSelector})
	if err != nil {
		return nil, classifyCreate(err)
	}
	counter := newKernelCounter()
	for _, p := range pods.Items {
		counter.add(p.Labels)
	}
	return counter.counts(), nil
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
	if l, err := r.cache.view(); err == nil && l.policies != nil {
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

// convergePolicy makes the NetworkPolicy of the network, also one whose spec or labels were
// changed in the cluster. A runtime with the isolation off makes none.
func (r *Runtime) convergePolicy(ctx context.Context, req network.Request) error {
	if r.opts.DisableNetworkIsolation {
		return nil
	}
	want, err := r.networkPolicy(req)
	if err != nil {
		return err
	}
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	cur, ok, err := r.policyOf(ctx, want.Name)
	if err != nil {
		return err
	}
	if !ok {
		var created bool
		cur, created, err = obtain(ctx, r.limit, c, want)
		if err != nil || created {
			return policyForbidden(err)
		}
	}
	if hasLabels(cur.Labels, want.Labels) && cur.Annotations[AnnotationHash] == want.Annotations[AnnotationHash] &&
		equality.Semantic.DeepEqual(cur.Spec, want.Spec) {
		return nil
	}
	want.ResourceVersion = cur.ResourceVersion
	return policyForbidden(replace(ctx, r.limit, c, want))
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
	// The cache may still hold a policy that the sync deletes as idle: create, do not read it.
	cur, created, err := obtain(ctx, r.limit, r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace), policy)
	if err != nil {
		return policyForbidden(err)
	}
	if !created && cur.DeletionTimestamp != nil {
		return fmt.Errorf("the NetworkPolicy %s is being deleted", policy.Name)
	}
	if !isMainKernel(req) {
		return nil
	}
	return r.markSessionPolicy(ctx, req)
}

// deleteIdlePolicy deletes the policy as the cache saw it: with its UID and resourceVersion as
// preconditions, so a policy that CreateKernel made again or changed since is not deleted. A
// conflict and an absent policy are not errors.
func (r *Runtime) deleteIdlePolicy(ctx context.Context, p *networkingv1.NetworkPolicy) error {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	uid, version := p.UID, p.ResourceVersion
	opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &version}}
	err = r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace).Delete(ctx, p.Name, opts)
	if err != nil && !apierrors.IsNotFound(err) && !apierrors.IsConflict(err) {
		return fmt.Errorf("delete the NetworkPolicy %s: %w", p.Name, classify(err))
	}
	return nil
}
