package kubernetes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// groupReport reads a replica group from the cache. It is absent when it has no Deployment of the
// runtime, no ReplicaSet and no replica Pod. The replicas are in the order of their creation.
func (r *Runtime) groupReport(ctx context.Context, l *listers, group replicagroup.ReplicaGroupID) (replicagroup.ReplicaGroupReport, error) {
	rep := replicagroup.ReplicaGroupReport{Group: group}
	d, err := r.cachedDeployment(l, group)
	if err != nil {
		return rep, err
	}
	selector := labels.SelectorFromSet(labels.Set{
		LabelManaged: "true", LabelKind: KindReplica, LabelReplicaGroup: group.String(),
	})
	pods, err := l.pods.Pods(r.cache.ns).List(selector)
	if err != nil {
		return rep, fmt.Errorf("list the pods of the replica group %s: %w", group, err)
	}
	sets, err := l.replicaSets.ReplicaSets(r.cache.ns).List(selector)
	if err != nil {
		return rep, fmt.Errorf("list the replica sets of the replica group %s: %w", group, err)
	}
	if d == nil && len(sets) == 0 && len(pods) == 0 {
		rep.Absent = true
		return rep, nil
	}
	if d != nil {
		if d.Spec.Replicas != nil {
			rep.Scale.Replicas = *d.Spec.Replicas
		}
		// Until the controller has seen the latest spec, the apply of the template is not confirmed.
		if d.Status.ObservedGeneration >= d.Generation {
			rep.Revision = revisionOf(d.Spec.Template.Labels)
		}
	}
	rep.Reason = groupReason(d, sets)
	slices.SortFunc(pods, func(a, b *corev1.Pod) int {
		return cmp.Or(a.CreationTimestamp.Compare(b.CreationTimestamp.Time), cmp.Compare(a.UID, b.UID))
	})
	for _, pod := range pods {
		replica, err := r.replicaReport(ctx, l, pod)
		if err != nil {
			return rep, err
		}
		if replica.State == replicagroup.ReplicaReady && rep.Revision != (deploymententity.RevisionID{}) && replica.Revision == rep.Revision {
			rep.Ready++
		}
		rep.Replicas = append(rep.Replicas, replica)
	}
	return rep, nil
}

// cachedDeployment is the Deployment the runtime made for the group, nil when there is none.
func (r *Runtime) cachedDeployment(l *listers, group replicagroup.ReplicaGroupID) (*appsv1.Deployment, error) {
	name := deploymentName(group.String())
	d, err := l.deployments.Deployments(r.cache.ns).Get(name)
	if err != nil {
		if err := ignoreNotFound(err); err != nil {
			return nil, fmt.Errorf("read the Deployment %s: %w", name, err)
		}
		return nil, nil
	}
	if !ownDeployment(d, group) {
		return nil, nil
	}
	return d, nil
}

// groupReason is why a replica group does not get its replicas: a ReplicaSet cannot create Pods
// (a quota, an admission), or the Deployment does not progress. d may be nil.
func groupReason(d *appsv1.Deployment, sets []*appsv1.ReplicaSet) string {
	slices.SortFunc(sets, func(a, b *appsv1.ReplicaSet) int {
		return cmp.Or(b.CreationTimestamp.Compare(a.CreationTimestamp.Time), cmp.Compare(a.Name, b.Name))
	})
	for _, s := range sets {
		for _, c := range s.Status.Conditions {
			if c.Type == appsv1.ReplicaSetReplicaFailure && c.Status == corev1.ConditionTrue {
				return c.Reason
			}
		}
	}
	if d == nil {
		return ""
	}
	for _, c := range d.Status.Conditions {
		if c.Type == appsv1.DeploymentProgressing && c.Status == corev1.ConditionFalse {
			return c.Reason
		}
	}
	return ""
}

// revisionOf is the revision the labels name, zero without one.
func revisionOf(l map[string]string) deploymententity.RevisionID {
	u, err := uuid.Parse(l[LabelRevision])
	if err != nil {
		return deploymententity.RevisionID{}
	}
	return entity.NewFieldID[deploymententity.RevisionKind](u)
}

// replicaReport maps a replica Pod. Its containers restart in the same Pod, so a container that
// ended does not end the replica, and the start is the one of the Pod, which a restart keeps.
func (r *Runtime) replicaReport(ctx context.Context, l *listers, pod *corev1.Pod) (replicagroup.ReplicaReport, error) {
	rep := replicagroup.ReplicaReport{ID: string(pod.UID), Revision: revisionOf(pod.Labels)}
	if pod.Spec.NodeName != "" && r.opts.Directory != nil {
		id, ok, err := r.opts.Directory.AgentID(ctx, pod.Spec.NodeName)
		if err != nil {
			return rep, fmt.Errorf("find the agent of the node %s: %w", pod.Spec.NodeName, err)
		}
		if ok {
			rep.Agent = id
		}
	}
	if s := pod.Status.StartTime; s != nil {
		rep.StartedAt = &s.Time
	}
	lost, err := r.nodeLost(l, pod.Spec.NodeName)
	if err != nil {
		return rep, err
	}
	main := mainContainer(pod)
	switch {
	case pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed:
		rep.State, rep.EndedAt = replicagroup.ReplicaTerminated, endOf(pod)
		if main != nil && main.State.Terminated != nil {
			rep.Reason = terminationReason(main.State.Terminated)
		} else {
			rep.Reason = cmp.Or(pod.Status.Reason, waitReason(pod))
		}
	case pod.DeletionTimestamp != nil:
		rep.State = replicagroup.ReplicaTerminating
	case lost:
		rep.State = replicagroup.ReplicaUnknown
	case podReady(pod):
		rep.State = replicagroup.ReplicaReady
	default:
		rep.State = replicagroup.ReplicaPending
		if main != nil && main.State.Running != nil {
			rep.State = replicagroup.ReplicaRunning
		}
		rep.Reason = waitReason(pod)
		if rep.Reason == "" && main != nil && main.State.Terminated != nil {
			rep.Reason = terminationReason(main.State.Terminated)
		}
	}
	rep.Allocation, err = r.replicaAllocation(l, pod)
	return rep, err
}

// nodeLost reports whether the cluster lost the connection to the node. A node the cache does not
// hold, deleted or without the node label key, is not known to be lost: the Pod decides.
func (r *Runtime) nodeLost(l *listers, name string) (bool, error) {
	if name == "" {
		return false, nil
	}
	node, err := l.nodes.Get(name)
	if err != nil {
		if err := ignoreNotFound(err); err != nil {
			return false, fmt.Errorf("read the node %s: %w", name, err)
		}
		return false, nil
	}
	return slices.ContainsFunc(node.Status.Conditions, func(c corev1.NodeCondition) bool {
		return c.Type == corev1.NodeReady && c.Status == corev1.ConditionUnknown
	}), nil
}

// endOf is when a finished Pod ended, nil when the Pod does not tell: when its last container
// finished, else when the cluster marked it to be disrupted, else when it stopped being ready. It
// is not before the start.
func endOf(pod *corev1.Pod) *time.Time {
	var end time.Time
	for _, s := range pod.Status.ContainerStatuses {
		if t := s.State.Terminated; t != nil && t.FinishedAt.After(end) {
			end = t.FinishedAt.Time
		}
	}
	if end.IsZero() {
		if c := podCondition(pod, corev1.DisruptionTarget); c != nil && c.Status == corev1.ConditionTrue {
			end = c.LastTransitionTime.Time
		}
	}
	if end.IsZero() {
		end = unreadyAt(pod)
	}
	if end.IsZero() {
		return nil
	}
	if s := pod.Status.StartTime; s != nil && end.Before(s.Time) {
		end = s.Time
	}
	return &end
}

// unreadyAt is when the Pod stopped being ready, zero when it may never have been: the condition
// of a Pod that never was changed last while it started, no later than it was scheduled and
// initialized.
func unreadyAt(pod *corev1.Pod) time.Time {
	ready := podCondition(pod, corev1.PodReady)
	if ready == nil || ready.Status != corev1.ConditionFalse {
		return time.Time{}
	}
	for _, t := range []corev1.PodConditionType{corev1.PodScheduled, corev1.PodInitialized} {
		if c := podCondition(pod, t); c != nil && !ready.LastTransitionTime.After(c.LastTransitionTime.Time) {
			return time.Time{}
		}
	}
	return ready.LastTransitionTime.Time
}

// podCondition is the condition of the type, nil when the Pod does not have it.
func podCondition(pod *corev1.Pod, t corev1.PodConditionType) *corev1.PodCondition {
	for i := range pod.Status.Conditions {
		if pod.Status.Conditions[i].Type == t {
			return &pod.Status.Conditions[i]
		}
	}
	return nil
}

// replicaAllocation reads the GPUs the claims of the Pod got, nil without a claim or while one of
// them cannot be read or is not allocated.
func (r *Runtime) replicaAllocation(l *listers, pod *corev1.Pod) (*container.Allocation, error) {
	var out *container.Allocation
	for _, s := range pod.Status.ResourceClaimStatuses {
		if s.ResourceClaimName == nil {
			continue
		}
		claim, err := l.claims.ResourceClaims(r.cache.ns).Get(*s.ResourceClaimName)
		if err != nil {
			if err := ignoreNotFound(err); err != nil {
				return nil, fmt.Errorf("read the claim %s: %w", *s.ResourceClaimName, err)
			}
			return nil, nil
		}
		if claim.Status.Allocation == nil {
			return nil, nil
		}
		if out == nil {
			out = &container.Allocation{}
		}
		out.Devices = append(out.Devices, r.claimDevices(claim)...)
	}
	return out, nil
}
