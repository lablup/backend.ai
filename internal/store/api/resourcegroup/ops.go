package resourcegroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a resource group and its permission graph node. The gate is the superadmin
// decision. A second default resource group is a conflict.
func (s *Store) Create(ctx context.Context, in resourcegroup.CreateInput) (resourcegroup.ResourceGroup, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the resource group it made.
type createWrite struct {
	s  *Store
	in resourcegroup.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcegroup.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourcegroup.ResourceGroup, error) {
	if err := w.in.Validate(); err != nil {
		return resourcegroup.ResourceGroup{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global})
}

func (createWrite) AuditTargets(rg resourcegroup.ResourceGroup) []entity.RuntimeID {
	return []entity.RuntimeID{rg.ID.Runtime()}
}

// Get returns a resource group, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each resource group of ids. One the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays, and a null description or
// session profile is cleared. A second default resource group is a conflict.
func (s *Store) Update(ctx context.Context, id entity.ResourceGroupID, in resourcegroup.UpdateInput) (resourcegroup.ResourceGroup, error) {
	return standard.Update(ctx, s.std, s.rows, resourcegroup.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each resource group of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []resourcegroup.UpdateItem) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// Purge deletes a resource group at once and returns it as it was. An agent, a session, a
// deployment, a deployment revision or a session template that names it is a conflict. A kernel
// has no resource group column and is covered by its session.
func (s *Store) Purge(ctx context.Context, id entity.ResourceGroupID) (resourcegroup.ResourceGroup, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each resource group of ids, each in its own savepoint. An item that
// fails is in Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.ResourceGroup], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
