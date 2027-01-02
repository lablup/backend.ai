package kubernetes

import (
	"context"
	"fmt"
	"maps"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/network"
)

// Networks is the runtime of the network Machine. Get it from Runtime.Networks.
type Networks struct{ rt *Runtime }

// Apply creates or restores the headless Service `n-<network id>` that resolves the names of the
// Pods which name it as their subdomain, ready or not, and the NetworkPolicy `np-<network id>`
// that lets the Pods of the network connect to each other (and, for the scope project, the
// kernel and replica Pods of its project). An object the cache holds as wanted costs no request. A runtime
// with the network isolation off makes no policy. A Service of the name that Backend.AI did not
// make is rejected.
func (n *Networks) Apply(ctx context.Context, req network.Request) (network.Reply, error) {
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
	if err := r.applyNetworkService(ctx, svc); err != nil {
		return networkReply(err)
	}
	return networkReply(r.convergePolicy(ctx, req))
}

// applyNetworkService makes the Service of a network what is wanted. A Service the cache holds
// as wanted costs no request; any other is read from the kube API, and only the fields the
// runtime sets are changed on it. One with neither the managed label nor the hash is not ours.
// One that has a cluster IP is made again, because the field cannot be changed; the delete holds
// the UID it compared, so a Service made since stays.
func (r *Runtime) applyNetworkService(ctx context.Context, want *corev1.Service) error {
	c := r.client.CoreV1().Services(r.opts.Namespace)
	cur, ok, err := r.serviceOf(ctx, want.Name)
	if err != nil {
		return err
	}
	if ok {
		if sameService(cur, want) {
			return nil
		}
		// The cache keeps a part of the fields only, and may be behind.
		cur, ok, err = find(ctx, r.limit, c, want.Name)
		if err != nil {
			return err
		}
	}
	if !ok {
		var created bool
		cur, created, err = obtain(ctx, r.limit, c, want)
		if err != nil || created {
			return err
		}
	}
	switch {
	case cur.Labels[LabelManaged] != "true" && cur.Annotations[AnnotationHash] == "":
		return foreignObject(want.Name)
	case sameService(cur, want):
		return nil
	case cur.Spec.ClusterIP != corev1.ClusterIPNone:
		uid := cur.UID
		opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}
		if err := remove(ctx, r.limit, drop(c, want.Name).with(opts)); err != nil {
			return err
		}
		_, _, err := obtain(ctx, r.limit, c, want)
		return err
	}
	// The fields the cluster filled and the labels and annotations of others are kept.
	next := cur.DeepCopy()
	next.Labels = merged(next.Labels, want.Labels)
	next.Annotations = merged(next.Annotations, want.Annotations)
	next.Spec.Selector = want.Spec.Selector
	next.Spec.PublishNotReadyAddresses = want.Spec.PublishNotReadyAddresses
	next.Spec.Ports = want.Spec.Ports
	return replace(ctx, r.limit, c, next)
}

// merged is base with every entry of set.
func merged(base, set map[string]string) map[string]string {
	out := map[string]string{}
	maps.Copy(out, base)
	maps.Copy(out, set)
	return out
}

// serviceOf reads the Service from the cache, or from the kube API before the cache has
// synchronized. ok is false when it is absent.
func (r *Runtime) serviceOf(ctx context.Context, name string) (*corev1.Service, bool, error) {
	if l, err := r.cache.view(); err == nil {
		svc, err := l.svcs.Services(r.opts.Namespace).Get(name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("read the Service %s: %w", name, err)
		}
		return svc, true, nil
	}
	return find(ctx, r.limit, r.client.CoreV1().Services(r.opts.Namespace), name)
}

// sameService reports whether the Service has what the runtime sets on it. A label another
// party added is not a difference.
func sameService(cur, want *corev1.Service) bool {
	return hasLabels(cur.Labels, want.Labels) &&
		cur.Annotations[AnnotationHash] == want.Annotations[AnnotationHash] &&
		cur.Spec.ClusterIP == want.Spec.ClusterIP &&
		cur.Spec.PublishNotReadyAddresses == want.Spec.PublishNotReadyAddresses &&
		maps.Equal(cur.Spec.Selector, want.Spec.Selector) &&
		len(cur.Spec.Ports) == 0
}

// hasLabels reports whether labels holds every label of want.
func hasLabels(labels, want map[string]string) bool {
	for k, v := range want {
		if got, ok := labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// Delete deletes the Service and the NetworkPolicy of the network. An absent object is success.
func (n *Networks) Delete(ctx context.Context, name string) error {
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
