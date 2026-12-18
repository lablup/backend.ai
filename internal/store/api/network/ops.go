package networkstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a network in the state creating, owned by the project, and tells the wake-up
// after the commit. The gate is the CREATE of networks in the project. The driver is the
// default network driver of the resource group (the one named, or else the first active one of
// the project): without one the create is invalid. A project that is not
// ready, and one with the most networks its resource policy allows, are a conflict. The worker
// makes the network in the runtime.
func (s *Store) Create(ctx context.Context, in network.CreateInput) (network.Network, error) {
	if err := in.Validate(); err != nil {
		return network.Network{}, err
	}
	n, err := pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
	if err != nil {
		return network.Network{}, err
	}
	s.std.Wakeup.Notify(network.Type())
	return n, nil
}

// createWrite is the write of Create. The audit entry names the network it made.
type createWrite struct {
	s  *Store
	in network.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: network.CreateOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (network.Network, error) {
	return row.Create(ctx, w.s.graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(n network.Network) []entity.RuntimeID {
	return []entity.RuntimeID{n.ID.Runtime()}
}

// Get returns a network whatever its state is, read from the primary. A read records no audit
// entry.
func (s *Store) Get(ctx context.Context, id entity.NetworkID) (network.Network, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each network of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the name or the allowed scope: a field left out stays. The runtime applies a new
// allowed scope at the next repair_network poll (one minute at most). A network whose purge is
// requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.NetworkID, in network.UpdateInput) (network.Network, error) {
	return standard.Update(ctx, s.std, s.rows, network.UpdateItem{ID: id, Input: in})
}

// Purge requests the permanent deletion: desired_state becomes purged, from any state, and the
// worker deletes the row once no unfinished session names the network. It does not delete the
// row. Repeating the request returns the same network. After the commit of a request that
// changed desired_state, it tells the wake-up that the network reconciler has work.
func (s *Store) Purge(ctx context.Context, id entity.NetworkID) (network.Network, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkPurge requests the permanent deletion of each network of ids. After the commit it
// tells the wake-up once when a succeeded item changed desired_state; items that repeat a
// request, are refused or fail do not count.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}
