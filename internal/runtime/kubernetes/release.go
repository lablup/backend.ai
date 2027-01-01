package kubernetes

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// isMainKernel reports whether the kernel of the request is the main kernel of its run: the first
// one of the role main. Its local rank follows the order of the groups.
func isMainKernel(req session.KernelRequest) bool {
	return req.ClusterRole == session.MainRole && req.ClusterIdx == 1
}

// ReleaseSession deletes the PodGroup and the NetworkPolicy of the session of the run. Both are
// named by the session, which a restart keeps, so one marked with the main kernel of another run
// is left (releaseShared).
func (k *Kernels) ReleaseSession(ctx context.Context, run entity.SessionRun) error {
	r := k.rt
	ns, id := r.opts.Namespace, run.Session.String()
	if !r.opts.DisablePodGroups {
		if err := releaseShared(ctx, r, sharedObject(r.client.SchedulingV1beta1().PodGroups(ns), id), run); err != nil {
			return err
		}
	}
	if r.opts.DisableNetworkIsolation {
		return nil
	}
	return releaseShared(ctx, r, sharedObject(r.client.NetworkingV1().NetworkPolicies(ns), sessionPolicyName(id)), run)
}

// shared is an object that the runs of a session share.
type shared[T metav1.Object, C remover[T]] struct {
	client C
	name   string
}

func sharedObject[T metav1.Object, C remover[T]](client C, name string) shared[T, C] {
	return shared[T, C]{client: client, name: name}
}

// releaseShared deletes the object the runs of a session share when it is of the run: marked with
// its main kernel, or not marked (an earlier version, or no main kernel used it yet) while no
// kernel of the session has an environ Secret, which every kernel of another run that uses it has.
// The delete has the UID and the resourceVersion as preconditions, so an object a new run marked
// since is kept and the release is asked again.
func releaseShared[T metav1.Object, C remover[T]](ctx context.Context, r *Runtime, obj shared[T, C], run entity.SessionRun) error {
	cur, ok, err := find[T](ctx, r.limit, obj.client, obj.name)
	if err != nil || !ok {
		return err
	}
	switch cur.GetLabels()[LabelMainKernel] {
	case run.MainKernel.String():
	case "":
		used, err := r.sessionHasEnviron(ctx, run.Session.String())
		if err != nil || used {
			return err
		}
	default:
		return nil
	}
	uid, version := cur.GetUID(), cur.GetResourceVersion()
	pre := metav1.Preconditions{UID: &uid, ResourceVersion: &version}
	return remove(ctx, r.limit, drop(obj.client, obj.name).with(metav1.DeleteOptions{Preconditions: &pre}))
}

// sessionHasEnviron reports whether a kernel of the session has an environ Secret. It reads the
// metadata, not the data of the Secrets.
func (r *Runtime) sessionHasEnviron(ctx context.Context, id string) (bool, error) {
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	secrets := r.opts.MetadataClient.Resource(corev1.SchemeGroupVersion.WithResource("secrets")).Namespace(r.opts.Namespace)
	found, err := secrets.List(ctx, metav1.ListOptions{LabelSelector: LabelSession + "=" + id + "," + LabelKind + "=" + KindEnviron})
	if err != nil {
		return false, classify(err)
	}
	return len(found.Items) > 0, nil
}

// markSessionPolicy marks the NetworkPolicy of the session with the main kernel of the request, as
// labelGroup does the PodGroup. The worker has no patch of NetworkPolicies, so it updates it.
func (r *Runtime) markSessionPolicy(ctx context.Context, req session.KernelRequest) error {
	c := r.client.NetworkingV1().NetworkPolicies(r.opts.Namespace)
	name := sessionPolicyName(req.SessionID.String())
	cur, ok, err := find(ctx, r.limit, c, name)
	if err != nil {
		return policyForbidden(err)
	}
	if !ok {
		// A release deleted it after the create: the request is retried.
		return fmt.Errorf("the NetworkPolicy %s was deleted", name)
	}
	main := req.Kernel.String()
	if cur.Labels[LabelMainKernel] == main {
		return nil
	}
	if cur.Labels == nil {
		cur.Labels = map[string]string{}
	}
	cur.Labels[LabelMainKernel] = main
	return policyForbidden(replace(ctx, r.limit, c, cur))
}
