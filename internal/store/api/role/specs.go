package rolestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/role"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/role/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a role: the row and its node, created in the scope
// that owns it.
type createSpec struct {
	q  *sqlgen.Queries
	in role.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (role.Role, error) {
	p := sqlgen.CreateRoleParams{
		Name:       c.in.Name,
		AutoAssign: c.in.AutoAssign,
		ScopeType:  string(c.in.Scope.ID.Type),
		ScopeID:    c.in.Scope.ID.UUID,
	}
	if c.in.Description != nil {
		p.Description = pgtype.Text{String: *c.in.Description, Valid: true}
	}
	created, err := c.q.CreateRole(ctx, tx, p)
	if err != nil {
		return role.Role{}, db.TranslateError(err, role.Type(), errcode.Create)
	}
	return toRole(sqlgen.GetRoleRow(created)), nil
}

func (createSpec) Target(r role.Role) entity.RuntimeID { return r.ID.Runtime() }

func (c createSpec) CreatedIn(role.Role) []entity.RuntimeID {
	return []entity.RuntimeID{c.in.Scope.ID}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. A role of the source system is a
// conflict.
type updateSpec struct {
	s  *Store
	id entity.RoleID
	in role.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[role.Role], error) {
	cur, found, err := db.Optional(u.s.q.LockRole(ctx, tx, u.id))
	if err != nil {
		return row.Updated[role.Role]{}, db.TranslateError(err, role.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[role.Role]{}, nil
	}
	if err := role.CheckSystem(errcode.Update, role.Source(cur.Source)); err != nil {
		return row.Updated[role.Role]{}, err
	}
	p := sqlgen.UpdateRoleParams{ID: u.id, ClearDescription: u.in.Description.IsNull()}
	if u.in.AutoAssign != nil {
		p.AutoAssign = pgtype.Bool{Bool: *u.in.AutoAssign, Valid: true}
	}
	if u.in.Name != nil {
		p.Name = pgtype.Text{String: *u.in.Name, Valid: true}
	}
	if d, ok := u.in.Description.Get(); ok {
		p.Description = pgtype.Text{String: d, Valid: true}
	}
	r, found, err := db.Optional(u.s.q.UpdateRole(ctx, tx, p))
	if err != nil {
		return row.Updated[role.Role]{}, db.TranslateError(err, role.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[role.Role]{}, nil
	}
	return row.Updated[role.Role]{Value: toRole(sqlgen.GetRoleRow(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// move is a lifetime request.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

// lifetimeSpec is the row.Updater of a soft delete or a restore: one guarded statement that
// changes the state. A role that holds the asked state is returned as it is, Unchanged.
type lifetimeSpec struct {
	s    *Store
	id   entity.RoleID
	op   errcode.Operation
	move move
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[role.Role], error) {
	cur, found, err := db.Optional(l.s.q.LockRole(ctx, tx, l.id))
	if err != nil {
		return row.Updated[role.Role]{}, db.TranslateError(err, role.Type(), l.op)
	}
	if !found {
		return row.Updated[role.Role]{}, nil
	}
	got := toRole(sqlgen.GetRoleRow(cur))
	if err := role.CheckSystem(l.op, got.Source); err != nil {
		return row.Updated[role.Role]{}, err
	}
	switch l.move {
	case moveSoftDelete:
		if got.State == lifecycle.StateDeleted {
			return row.Updated[role.Role]{Value: got, Change: row.Unchanged}, nil
		}
		_, err = l.s.q.SoftDeleteRole(ctx, tx, l.id)
	case moveRestore:
		if got.State == lifecycle.StateReady {
			return row.Updated[role.Role]{Value: got, Change: row.Unchanged}, nil
		}
		if err := l.checkScope(ctx, tx, got); err != nil {
			return row.Updated[role.Role]{}, err
		}
		_, err = l.s.q.RestoreRole(ctx, tx, l.id)
	case movePurge:
		return row.Updated[role.Role]{}, errcode.NewEntity(role.Type(), l.op, errcode.Internal).WithMsg("a role is purged in the request")
	}
	if err != nil {
		return row.Updated[role.Role]{}, db.TranslateError(err, role.Type(), l.op)
	}
	after, err := l.s.q.GetRole(ctx, tx, l.id)
	if err != nil {
		return row.Updated[role.Role]{}, db.TranslateError(err, role.Type(), l.op)
	}
	return row.Updated[role.Role]{Value: toRole(after), Change: row.Changed}, nil
}

// checkScope is the conflict of a restore of a role whose scope is not ready.
func (l lifetimeSpec) checkScope(ctx context.Context, tx pgx.Tx, got role.Role) error {
	state, found, err := db.Optional(l.s.q.RoleScopeState(ctx, tx, sqlgen.RoleScopeStateParams{
		ScopeID: got.ScopeID, ScopeType: string(got.ScopeType),
	}))
	if err != nil {
		return db.TranslateError(err, role.Type(), errcode.Restore)
	}
	if !found || lifecycle.State(state) != lifecycle.StateReady {
		return role.ScopeNotReady()
	}
	return nil
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a role.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.RoleID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteRole(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, role.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
