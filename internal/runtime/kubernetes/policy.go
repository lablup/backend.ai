package kubernetes

import (
	"context"
	"errors"
	"fmt"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/network"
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
	id := req.ID.String()
	peers := []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{MatchLabels: map[string]string{LabelNetwork: id}}}}
	switch req.AllowedScope {
	case network.AllowedIsolated, "":
	case network.AllowedProject:
		if req.ProjectID.IsZero() {
			return nil, rejected(CodeInvalid, "the network of the scope project has no project")
		}
		peers = append(peers, networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{LabelManaged: "true", LabelKind: KindPod, LabelProject: req.ProjectID.String()},
		}})
	default:
		return nil, rejected(CodeInvalid, fmt.Sprintf("the allowed scope %q of the network is not isolated or project", string(req.AllowedScope)))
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

// syncPolicies makes the base policies of the namespace, or, for a runtime with the network
// isolation off, deletes every NetworkPolicy the runtime made.
func (r *Runtime) syncPolicies(ctx context.Context) error {
	if r.opts.DisableNetworkIsolation {
		return r.dropPolicies(ctx)
	}
	return r.ensureBasePolicies(ctx)
}

// ensureBasePolicies makes the base policies of the namespace.
func (r *Runtime) ensureBasePolicies(ctx context.Context) error {
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	policies, err := r.basePolicies()
	if err != nil {
		return err
	}
	for _, p := range policies {
		if err := converge(ctx, r.limit, c, p); err != nil {
			return err
		}
	}
	return nil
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
	return converge(ctx, r.limit, r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace), policy)
}
