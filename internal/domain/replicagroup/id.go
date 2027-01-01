package replicagroup

import "github.com/lablup/backend.ai/internal/domain/entity"

// ReplicaGroupKind is the kind of a replica group, a field of a deployment. It has no node of
// its own in the permission graph; the kind types the id the worker and the history use.
type ReplicaGroupKind struct{}

// Type returns "replica_group".
func (ReplicaGroupKind) Type() entity.Type { return "replica_group" }

// ReplicaGroupID identifies a replica group.
type ReplicaGroupID = entity.ID[ReplicaGroupKind]
