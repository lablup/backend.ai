package kubernetes

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/deployment/replicagroup"
)

// ReplicaGroups is the runtime of the replica groups. Get it from Runtime.ReplicaGroups. The
// runtime does not run replica groups yet: it rejects an apply and a scale and makes no object.
type ReplicaGroups struct{ rt *Runtime }

// ReplicaGroups is the runtime of the replica groups.
func (r *Runtime) ReplicaGroups() *ReplicaGroups { return &ReplicaGroups{rt: r} }

// Apply rejects the spec.
func (*ReplicaGroups) Apply(context.Context, replicagroup.ReplicaGroupSpec) (replicagroup.Reply, error) {
	return unsupportedReplicaGroup(), nil
}

// Scale rejects the scale.
func (*ReplicaGroups) Scale(context.Context, deployment.ReplicaGroupID, replicagroup.Scale) (replicagroup.Reply, error) {
	return unsupportedReplicaGroup(), nil
}

// Delete succeeds: no group exists.
func (*ReplicaGroups) Delete(context.Context, deployment.ReplicaGroupID) error { return nil }

// Observe reports each group as absent. It fails with ErrNotSynced until the cache is
// synchronized.
func (g *ReplicaGroups) Observe(_ context.Context, groups []deployment.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	if _, err := g.rt.cache.view(); err != nil {
		return nil, err
	}
	out := make([]replicagroup.ReplicaGroupReport, 0, len(groups))
	for _, id := range groups {
		out = append(out, replicagroup.ReplicaGroupReport{Group: id, Absent: true})
	}
	return out, nil
}

func unsupportedReplicaGroup() replicagroup.Reply {
	return replicagroup.Reply{
		Rejected: true, Code: "replica_group_unsupported", Message: "the kubernetes environment does not support replica groups yet",
	}
}
