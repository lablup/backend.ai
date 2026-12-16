package systemsessionenvironstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an environ in a domain or a project and its permission graph node. The gate is
// the CREATE in the scope, the scope must be ready, and the key is one per scope.
func (s *Store) Create(ctx context.Context, in systemsessionenviron.CreateInput) (systemsessionenviron.SystemSessionEnviron, error) {
	if err := in.Validate(); err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, err
	}
	var scope entity.RuntimeID
	if in.ScopeType == systemsessionenviron.ScopeDomain {
		scope = entity.NewID[entity.DomainKind](in.ScopeID).Runtime()
	} else {
		scope = entity.NewID[entity.ProjectKind](in.ScopeID).Runtime()
	}
	spec := createSpec{q: s.q, key: in.Key, source: in.ValueSource, typ: in.ScopeType, scope: scope, scopeID: in.ScopeID}
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, spec: spec, req: rbac.ScopeRequirement{Op: systemsessionenviron.CreateOperation(), Scopes: []entity.RuntimeID{scope}}})
}

// PublicCreate makes a public environ, created in the public scope. The gate is the global CREATE.
func (s *Store) PublicCreate(ctx context.Context, in systemsessionenviron.PublicInput) (systemsessionenviron.SystemSessionEnviron, error) {
	if err := in.Validate(); err != nil {
		return systemsessionenviron.SystemSessionEnviron{}, err
	}
	spec := createSpec{q: s.q, key: in.Key, source: in.ValueSource, typ: systemsessionenviron.ScopePublic, scope: s.public, scopeID: s.public.UUID}
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, spec: spec, req: rbac.GlobalRequirement{Op: systemsessionenviron.PublicCreateOperation()}})
}

// createWrite is the write of a create. The audit entry names the row it made.
type createWrite struct {
	s    *Store
	spec createSpec
	req  rbac.Requirement
}

func (w createWrite) Requirement() rbac.Requirement { return w.req }

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (systemsessionenviron.SystemSessionEnviron, error) {
	return row.Create(ctx, w.s.std.Graph, tx, w.spec)
}

func (createWrite) AuditTargets(v systemsessionenviron.SystemSessionEnviron) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an environ, a deleted one too. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.SystemSessionEnvironID) (systemsessionenviron.SystemSessionEnviron, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each environ of ids. One the acting user cannot read or that does not exist is
// in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the key. A deleted environ is a conflict, and so is a key the scope has.
func (s *Store) Update(ctx context.Context, id entity.SystemSessionEnvironID, in systemsessionenviron.UpdateInput) (systemsessionenviron.SystemSessionEnviron, error) {
	return standard.Update(ctx, s.std, s.rows, systemsessionenviron.UpdateItem{ID: id, Input: in})
}

// SoftDelete changes state to deleted. A deleted environ stays as it is.
func (s *Store) SoftDelete(ctx context.Context, id entity.SystemSessionEnvironID) (systemsessionenviron.SystemSessionEnviron, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready. The scope must be ready.
func (s *Store) Restore(ctx context.Context, id entity.SystemSessionEnvironID) (systemsessionenviron.SystemSessionEnviron, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// Purge deletes the row and its graph node in the request, a ready row too.
func (s *Store) Purge(ctx context.Context, id entity.SystemSessionEnvironID) (systemsessionenviron.SystemSessionEnviron, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each environ of ids. An item that fails is in Failed and
// does not undo the others.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each environ of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// PartialBulkPurge purges each environ of ids.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.SystemSessionEnvironID) (query.Partial[entity.SystemSessionEnvironID, systemsessionenviron.SystemSessionEnviron], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
