package namespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a namespace with its permission graph node. The gate is the global create.
// A server that does not exist is not found, and one whose purge is requested is a conflict.
func (s *Store) Create(ctx context.Context, in registrynamespace.CreateInput) (registrynamespace.Namespace, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the namespace it made.
type createWrite struct {
	s  *Store
	in registrynamespace.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: registrynamespace.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registrynamespace.Namespace, error) {
	if err := w.in.Validate(); err != nil {
		return registrynamespace.Namespace{}, err
	}
	v, err := row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global, history: w.s.history})
	if err != nil {
		return registrynamespace.Namespace{}, err
	}
	return v, w.s.public.set(ctx, tx, v)
}

func (createWrite) AuditTargets(v registrynamespace.Namespace) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns a namespace whatever its desired state is, read from the primary. A read
// records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registrynamespace.Namespace, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each namespace of ids. A namespace the acting user cannot read or that does
// not exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ContainerRegistryNamespaceID) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays. A namespace whose purge is
// requested is a conflict.
func (s *Store) Update(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.UpdateInput) (registrynamespace.Namespace, error) {
	return standard.Update(ctx, s.std, s.rows, registrynamespace.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each namespace of items. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []registrynamespace.UpdateItem) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// UpdateIsGlobal changes is_global. A namespace whose purge is requested is a conflict.
func (s *Store) UpdateIsGlobal(ctx context.Context, id entity.ContainerRegistryNamespaceID, in registrynamespace.IsGlobalInput) (registrynamespace.Namespace, error) {
	return standard.Update(ctx, s.std, isGlobalRows{namespaceRows: s.rows}, registrynamespace.IsGlobalItem{ID: id, Input: in})
}

// Purge requests the permanent deletion of a namespace and its images. It sets desired_state
// to purged and does not wait for the worker; a repeated request returns the same namespace.
func (s *Store) Purge(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registrynamespace.Namespace, error) {
	return standard.Purge(ctx, s.std, s.rows, id)
}

// PartialBulkPurge requests the purge of each namespace of ids. An item that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ContainerRegistryNamespaceID) (query.Partial[entity.ContainerRegistryNamespaceID, registrynamespace.Namespace], error) {
	return standard.PartialBulkPurge(ctx, s.std, s.rows, ids)
}
