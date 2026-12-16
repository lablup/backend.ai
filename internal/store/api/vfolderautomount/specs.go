package vfolderautomountstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/vfolderautomount/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of an auto mount of a project or a user. Record writes
// the first state with the creator as the actor.
type createSpec struct {
	q       *sqlgen.Queries
	in      vfolderautomount.CreateInput
	history *history.Writer
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (vfolderautomount.AutoMount, error) {
	created, err := c.q.CreateVFolderAutoMount(ctx, tx, sqlgen.CreateVFolderAutoMountParams{
		ProjectID:        c.in.ProjectID,
		UserID:           c.in.UserID,
		VfolderID:        c.in.VFolderID,
		MountDestination: c.in.MountDestination,
		Subpath:          c.in.SubpathValue(),
		MountPermission:  string(c.in.MountPermission),
	})
	if err != nil {
		return vfolderautomount.AutoMount{}, db.TranslateError(err, vfolderautomount.Type(), errcode.Create)
	}
	return toAutoMount(sqlgen.GetVFolderAutoMountRow(created)), nil
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, m vfolderautomount.AutoMount) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: m.ID.Runtime(), To: m.State})
}

func (createSpec) Target(m vfolderautomount.AutoMount) entity.RuntimeID { return m.ID.Runtime() }

func (c createSpec) CreatedIn(vfolderautomount.AutoMount) []entity.RuntimeID {
	scope, _ := c.in.Scope()
	return []entity.RuntimeID{scope}
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{vfolderInScope{q: c.q, in: c.in}}
}

// vfolderInScope rejects a create whose vfolder does not exist (404), belongs to another
// project than the project, or than the personal project of the user (409), or is not ready
// (409).
type vfolderInScope struct {
	q  *sqlgen.Queries
	in vfolderautomount.CreateInput
}

func (p vfolderInScope) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	v, found, err := db.Optional(p.q.LockVFolderOfAutoMount(ctx, tx, p.in.VFolderID))
	if err != nil {
		return false, db.TranslateError(err, vfolderautomount.Type(), errcode.Create)
	}
	if !found {
		return false, errcode.NewEntity(vfolderautomount.Type(), errcode.Create, errcode.NotFound).WithMsg("the vfolder does not exist")
	}
	owner, ok, err := p.projectOfScope(ctx, tx)
	if err != nil {
		return false, err
	}
	if !ok || owner != v.ProjectID {
		return false, vfolderautomount.ErrOutsideScope(errcode.Create)
	}
	return lifecycle.State(v.State) != lifecycle.StateReady, nil
}

// projectOfScope returns the project the vfolder has to belong to: the project of the scope, or
// the personal project of the user.
func (p vfolderInScope) projectOfScope(ctx context.Context, tx pgx.Tx) (entity.ProjectID, bool, error) {
	if p.in.ProjectID != nil {
		return *p.in.ProjectID, true, nil
	}
	id, found, err := db.Optional(p.q.PersonalProjectOfUser(ctx, tx, p.in.UserID))
	if err != nil {
		return entity.ProjectID{}, false, db.TranslateError(err, vfolderautomount.Type(), errcode.Create)
	}
	return id, found, nil
}

func (p vfolderInScope) Err() error { return vfolderautomount.ErrVFolderNotReady(errcode.Create) }

// updateSpec is the row.Updater of the fields a user edits. A deleted auto mount is a conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.VFolderAutoMountID
	in vfolderautomount.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[vfolderautomount.AutoMount], error) {
	locked, found, err := db.Optional(u.q.LockVFolderAutoMount(ctx, tx, u.id))
	if err != nil {
		return row.Updated[vfolderautomount.AutoMount]{}, db.TranslateError(err, vfolderautomount.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[vfolderautomount.AutoMount]{}, nil
	}
	if err := vfolderautomount.CheckUpdatable(lifecycle.State(locked.State)); err != nil {
		return row.Updated[vfolderautomount.AutoMount]{}, err
	}
	p := sqlgen.UpdateVFolderAutoMountParams{ID: u.id}
	if v, ok := u.in.MountDestination.Get(); ok {
		p.MountDestination = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.Subpath.Get(); ok {
		p.Subpath = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.MountPermission.Get(); ok {
		p.MountPermission = pgtype.Text{String: string(v), Valid: true}
	}
	r, err := u.q.UpdateVFolderAutoMount(ctx, tx, p)
	if err != nil {
		return row.Updated[vfolderautomount.AutoMount]{}, db.TranslateError(err, vfolderautomount.Type(), errcode.Update)
	}
	return row.Updated[vfolderautomount.AutoMount]{Value: toAutoMount(sqlgen.GetVFolderAutoMountRow(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a soft deleted auto mount.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.VFolderAutoMountID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteVFolderAutoMount(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, vfolderautomount.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
