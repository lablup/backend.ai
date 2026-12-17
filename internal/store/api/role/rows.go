package rolestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/role/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// roleRows is the roles table as the standard operations see it: standard.Lifetime,
// standard.Edit, standard.Searchable and standard.Immediate. The lifetime of a role has no
// purge request: Purge deletes the row at once (standard.PurgeNow), so RequestPurgeRow is not
// called.
type roleRows struct {
	s *Store
}

func (roleRows) Type() entity.Type { return role.Type() }

func (roleRows) Ops() standard.Ops {
	return standard.Ops{
		Get:                   role.GetOperation(),
		Update:                role.UpdateOperation(),
		SoftDelete:            role.SoftDeleteOperation(),
		Restore:               role.RestoreOperation(),
		Purge:                 role.PurgeOperation(),
		BulkGet:               role.BulkGetOperation(),
		PartialBulkUpdate:     role.PartialBulkUpdateOperation(),
		PartialBulkSoftDelete: role.PartialBulkSoftDeleteOperation(),
		PartialBulkRestore:    role.PartialBulkRestoreOperation(),
		PartialBulkPurge:      role.PartialBulkPurgeOperation(),
	}
}

func (roleRows) ValidateIDs(op errcode.Operation, ids []entity.RoleID) error {
	return role.ValidateBulkIDs(op, ids)
}

func (r roleRows) Read(ctx context.Context, tx pgx.Tx, id entity.RoleID, op errcode.Operation) (role.Role, error) {
	got, err := r.s.q.GetRole(ctx, tx, id)
	if err != nil {
		return role.Role{}, db.TranslateError(err, role.Type(), op)
	}
	return toRole(got), nil
}

// Lock reads the row of id and holds its lock until the end of the transaction. A purge needs
// a soft deleted role of the source custom: any other is a conflict.
func (r roleRows) Lock(ctx context.Context, tx pgx.Tx, id entity.RoleID, op errcode.Operation) (role.Role, error) {
	cur, err := r.s.q.LockRole(ctx, tx, id)
	if err != nil {
		return role.Role{}, db.TranslateError(err, role.Type(), op)
	}
	out := toRole(sqlgen.GetRoleRow(cur))
	if err := role.CheckSystem(op, out.Source); err != nil {
		return role.Role{}, err
	}
	if out.State != lifecycle.StateDeleted {
		return role.Role{}, role.PurgeNeedsDeleted()
	}
	return out, nil
}

func (r roleRows) PurgeRow(id entity.RoleID) row.Purger { return purgeSpec{q: r.s.q, id: id} }

// Updatable checks that the role may be updated, for an input that changes nothing.
func (roleRows) Updatable(cur role.Role) error { return role.CheckSystem(errcode.Update, cur.Source) }

func (r roleRows) UpdateRow(id entity.RoleID, in role.UpdateInput) row.Updater[role.Role] {
	return updateSpec{s: r.s, id: id, in: in}
}

func (r roleRows) SoftDeleteRow(id entity.RoleID) row.Updater[role.Role] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.SoftDelete, move: moveSoftDelete}
}

func (r roleRows) RestoreRow(id entity.RoleID) row.Updater[role.Role] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Restore, move: moveRestore}
}

// RequestPurgeRow is not used: a role is purged in the request.
func (r roleRows) RequestPurgeRow(id entity.RoleID) row.PurgeRequester[role.Role] {
	return lifetimeSpec{s: r.s, id: id, op: errcode.Purge, move: movePurge}
}

func (roleRows) SearchOp() rbac.GlobalOp { return role.SearchOperation() }

func (r roleRows) Searcher() *search.Searcher[role.Role] { return r.s.searcher }

func (r roleRows) SearchQuery(in role.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in, nil)
}
