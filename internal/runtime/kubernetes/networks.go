package kubernetes

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/network"
)

// Networks is the runtime of the network Machine. Get it from Runtime.Networks.
type Networks struct{ rt *Runtime }

// CreateNetwork creates the headless Service `n-<network id>` that resolves the names of the
// Pods which name it as their subdomain, ready or not, and the NetworkPolicy `np-<network id>`
// that lets the Pods of the network connect to each other (and, for the scope project, the
// kernel Pods of its project). A runtime with the network isolation off makes no policy.
func (n *Networks) CreateNetwork(ctx context.Context, req network.Request) (network.Reply, error) {
	r := n.rt
	id := req.ID.String()
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: serviceName(id), Namespace: r.opts.Namespace, Labels: map[string]string{
			LabelManaged: "true", LabelKind: KindNetwork, LabelNetwork: id,
		}},
		Spec: corev1.ServiceSpec{
			ClusterIP: corev1.ClusterIPNone, PublishNotReadyAddresses: true,
			Selector: map[string]string{LabelNetwork: id},
		},
	}
	svc, err := stamp(svc)
	if err != nil {
		return network.Reply{}, err
	}
	if err := ensure(ctx, r.limit, r.client.CoreV1().Services(r.opts.Namespace), svc); err != nil {
		return networkReply(err)
	}
	return networkReply(r.convergePolicy(ctx, req))
}

// RepairNetwork creates the network that is absent, and makes the NetworkPolicy of one that
// exists what its allowed scope says.
func (n *Networks) RepairNetwork(ctx context.Context, req network.Request) (network.Reply, error) {
	r := n.rt
	reports, err := n.Observe(ctx, []string{req.ID.String()})
	if err != nil {
		return network.Reply{}, err
	}
	if len(reports) == 1 && reports[0].State == network.ObservedCreated {
		return networkReply(r.convergePolicy(ctx, req))
	}
	return n.CreateNetwork(ctx, req)
}

// PurgeNetwork deletes the Service and the NetworkPolicy of the network. An absent object is success.
func (n *Networks) PurgeNetwork(ctx context.Context, name string) error {
	r := n.rt
	if err := remove(ctx, r.limit, drop(r.client.CoreV1().Services(r.opts.Namespace), serviceName(name))); err != nil {
		return err
	}
	return remove(ctx, r.limit, drop(r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace), policyName(name)))
}

// Observe returns the report of each network of names, from the cache.
func (n *Networks) Observe(_ context.Context, names []string) ([]network.Report, error) {
	l, err := n.rt.cache.view()
	if err != nil {
		return nil, err
	}
	return n.rt.networkReports(l, names), nil
}

func (r *Runtime) networkReports(l *listers, names []string) []network.Report {
	out := make([]network.Report, 0, len(names))
	for _, name := range names {
		state := network.ObservedAbsent
		if _, err := l.svcs.Services(r.cache.ns).Get(serviceName(name)); err == nil {
			state = network.ObservedCreated
		}
		out = append(out, network.Report{Name: name, State: state})
	}
	return out
}
