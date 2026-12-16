package rolestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a custom role and its permission graph node in the scope that owns it. The
// caller needs the CREATE of the role type in the scope.
func (s *Store) Create(ctx context.Context, in role.CreateInput) (role.Role, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the role it made.
type createWrite struct {
	s  *Store
	in role.CreateInput
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: role.CreateOperation(), Scopes: []entity.RuntimeID{w.in.Scope.ID}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (role.Role, error) {
	if err := w.in.Validate(); err != nil {
		return role.Role{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec{q: w.s.q, in: w.in})
}

func (createWrite) AuditTargets(r role.Role) []entity.RuntimeID {
	return []entity.RuntimeID{r.ID.Runtime()}
}

// Get returns a role, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.RoleID) (role.Role, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each role of ids. One the acting user cannot read or that does not exist is
// in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.RoleID) (query.Partial[entity.RoleID, role.Role], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays, and a null description is cleared.
// A role of the source system is a conflict.
func (s *Store) Update(ctx context.Context, id entity.RoleID, in role.UpdateInput) (role.Role, error) {
	return standard.Update(ctx, s.std, s.rows, role.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each role of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []role.UpdateItem) (query.Partial[entity.RoleID, role.Role], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. The grants stay and the role drops out of the
// permission decision. A role of the source system is a conflict.
func (s *Store) SoftDelete(ctx context.Context, id entity.RoleID) (role.Role, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready. The scope of the role has to be ready.
func (s *Store) Restore(ctx context.Context, id entity.RoleID) (role.Role, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each role of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []entity.RoleID) (query.Partial[entity.RoleID, role.Role], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each role of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []entity.RoleID) (query.Partial[entity.RoleID, role.Role], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// Purge deletes a soft deleted role at once, with its permissions, its relations and its
// graph node, and returns it as it was. A role that is not soft deleted and a role of the
// source system are a conflict.
func (s *Store) Purge(ctx context.Context, id entity.RoleID) (role.Role, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each role of ids, each in its own savepoint. An item that fails is in
// Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.RoleID) (query.Partial[entity.RoleID, role.Role], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
