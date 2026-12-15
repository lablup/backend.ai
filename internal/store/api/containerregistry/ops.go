package registrystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a server with its permission graph node. The gate is the global create.
func (s *Store) Create(ctx context.Context, in containerregistry.CreateInput) (containerregistry.Registry, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the server it made.
type createWrite struct {
	s  *Store
	in containerregistry.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: containerregistry.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (containerregistry.Registry, error) {
	if err := w.in.Validate(); err != nil {
		return containerregistry.Registry{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global, history: w.s.history})
}

func (createWrite) AuditTargets(v containerregistry.Registry) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a server whatever its desired state is, read from the primary. A read records
// no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ContainerRegistryID) (containerregistry.Registry, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each server of ids. A server the acting user cannot read or that does not
// exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ContainerRegistryID) (query.Partial[entity.ContainerRegistryID, containerregistry.Registry], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. A server whose purge is
// requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.ContainerRegistryID, in containerregistry.UpdateInput) (containerregistry.Registry, error) {
	return standard.Update(ctx, s.std, s.rows, containerregistry.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each server of items. An item that fails is in Failed and does
// not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []containerregistry.UpdateItem) (query.Partial[entity.ContainerRegistryID, containerregistry.Registry], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}
