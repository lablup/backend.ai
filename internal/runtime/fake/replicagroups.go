package fake

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/deployment/replicagroup"
)

// ReplicaGroups is the fake runtime of the replica groups. It runs none: it rejects an apply and
// a scale and reports every group as absent.
type ReplicaGroups struct{}

// NewReplicaGroups returns the fake runtime of the replica groups.
func NewReplicaGroups() *ReplicaGroups { return &ReplicaGroups{} }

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

// Observe reports each group as absent.
func (*ReplicaGroups) Observe(_ context.Context, groups []deployment.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	out := make([]replicagroup.ReplicaGroupReport, 0, len(groups))
	for _, id := range groups {
		out = append(out, replicagroup.ReplicaGroupReport{Group: id, Absent: true})
	}
	return out, nil
}

func unsupportedReplicaGroup() replicagroup.Reply {
	return replicagroup.Reply{
		Rejected: true, Code: "replica_group_unsupported", Message: "the fake environment does not support replica groups",
	}
}
