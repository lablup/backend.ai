package rolepresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// publicScopeName is the name the role name template of a public preset renders for the scope.
const publicScopeName = "public"

// createSpec is the row.EntityCreator of a role preset: the row, its permission presets and its
// node, created in the global scope.
type createSpec struct {
	s  *Store
	in rolepreset.CreateInput
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (rolepreset.RolePreset, error) {
	scopeType, scopeID := c.s.storedScope(c.in.ScopeType)
	p := sqlgen.CreateRolePresetParams{
		Name: c.in.Name, ScopeType: scopeType, ScopeID: scopeID, AutoAssign: c.in.AutoAssign, AutoAssignToOwner: c.in.AutoAssignToOwner,
	}
	if c.in.RoleNameTemplate != nil {
		p.RoleNameTemplate = pgtype.Text{String: *c.in.RoleNameTemplate, Valid: true}
	}
	created, err := c.s.q.CreateRolePreset(ctx, tx, p)
	if err != nil {
		return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Create)
	}
	for _, it := range c.in.Permissions {
		if _, err := c.s.q.InsertRolePresetPermission(ctx, tx, sqlgen.InsertRolePresetPermissionParams{
			RolePresetID: created.ID, EntityType: it.EntityType, Permission: int16(it.Bit),
		}); err != nil {
			return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Create)
		}
	}
	if c.s.isPublic(toPreset(sqlgen.GetRolePresetRow(created))) {
		ps := graph.PresetScope{Preset: created.ID, Scope: c.s.public}
		if err := c.s.std.Graph.ProvisionPresetRole(ctx, tx, ps, graph.RoleTemplate{ScopeName: publicScopeName}); err != nil {
			return rolepreset.RolePreset{}, err
		}
	}
	return toPreset(sqlgen.GetRolePresetRow(created)), nil
}

func (createSpec) Target(p rolepreset.RolePreset) entity.RuntimeID { return p.ID.Runtime() }

func (c createSpec) CreatedIn(rolepreset.RolePreset) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. The roles made from the preset
// follow a change of the name, the template and autoAssign in the same transaction.
type updateSpec struct {
	s  *Store
	id entity.RolePresetID
	in rolepreset.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[rolepreset.RolePreset], error) {
	cur, found, err := db.Optional(u.s.q.LockRolePreset(ctx, tx, u.id))
	if err != nil {
		return row.Updated[rolepreset.RolePreset]{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[rolepreset.RolePreset]{}, nil
	}
	before := toPreset(sqlgen.GetRolePresetRow(cur))
	p := sqlgen.UpdateRolePresetParams{ID: u.id, ClearTemplate: u.in.RoleNameTemplate.IsNull()}
	if u.in.Name != nil {
		p.Name = pgtype.Text{String: *u.in.Name, Valid: true}
	}
	if v, ok := u.in.RoleNameTemplate.Get(); ok {
		p.RoleNameTemplate = pgtype.Text{String: v, Valid: true}
	}
	if u.in.AutoAssign != nil {
		p.AutoAssign = pgtype.Bool{Bool: *u.in.AutoAssign, Valid: true}
	}
	if u.in.AutoAssignToOwner != nil {
		p.AutoAssignToOwner = pgtype.Bool{Bool: *u.in.AutoAssignToOwner, Valid: true}
	}
	if err := rolepreset.CheckOwnerAssign(errcode.Update, before.ScopeType, u.in.AutoAssignToOwner != nil && *u.in.AutoAssignToOwner); err != nil {
		return row.Updated[rolepreset.RolePreset]{}, err
	}
	r, found, err := db.Optional(u.s.q.UpdateRolePreset(ctx, tx, p))
	if err != nil {
		return row.Updated[rolepreset.RolePreset]{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[rolepreset.RolePreset]{}, nil
	}
	after := toPreset(sqlgen.GetRolePresetRow(r))
	if err := u.s.propagateFields(ctx, tx, before, after); err != nil {
		return row.Updated[rolepreset.RolePreset]{}, err
	}
	return row.Updated[rolepreset.RolePreset]{Value: after, Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// lifetimeSpec is the row.Updater of a soft delete or a restore. A preset that holds the asked
// state is returned as it is, Unchanged. The roles made from the preset stay as they are.
// move is a lifetime request.
type move int

const (
	moveSoftDelete move = iota
	moveRestore
	movePurge
)

type lifetimeSpec struct {
	s    *Store
	id   entity.RolePresetID
	op   errcode.Operation
	move move
}

func (l lifetimeSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[rolepreset.RolePreset], error) {
	cur, found, err := db.Optional(l.s.q.LockRolePreset(ctx, tx, l.id))
	if err != nil {
		return row.Updated[rolepreset.RolePreset]{}, db.TranslateError(err, rolepreset.Type(), l.op)
	}
	if !found {
		return row.Updated[rolepreset.RolePreset]{}, nil
	}
	got := toPreset(sqlgen.GetRolePresetRow(cur))
	switch l.move {
	case moveSoftDelete:
		if got.State == lifecycle.StateDeleted {
			return row.Updated[rolepreset.RolePreset]{Value: got, Change: row.Unchanged}, nil
		}
		_, err = l.s.q.SoftDeleteRolePreset(ctx, tx, l.id)
	case moveRestore:
		if got.State == lifecycle.StateReady {
			return row.Updated[rolepreset.RolePreset]{Value: got, Change: row.Unchanged}, nil
		}
		_, err = l.s.q.RestoreRolePreset(ctx, tx, l.id)
	case movePurge:
		return row.Updated[rolepreset.RolePreset]{}, errcode.NewEntity(rolepreset.Type(), l.op, errcode.Internal).WithMsg("a role preset is purged in the request")
	}
	if err != nil {
		return row.Updated[rolepreset.RolePreset]{}, db.TranslateError(err, rolepreset.Type(), l.op)
	}
	after, err := l.s.q.GetRolePreset(ctx, tx, l.id)
	if err != nil {
		return row.Updated[rolepreset.RolePreset]{}, db.TranslateError(err, rolepreset.Type(), l.op)
	}
	return row.Updated[rolepreset.RolePreset]{Value: toPreset(after), Change: row.Changed}, nil
}

func (lifetimeSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a role preset.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.RolePresetID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.DeleteRolePreset(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, rolepreset.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }

// storedScope is the scope type and the scope id a preset is stored with. A preset of the scope
// type public is stored the way main stores it: the type of the public singleton (global) and its id.
func (s *Store) storedScope(t entity.Type) (string, uuid.NullUUID) {
	if t == rolepreset.PublicScopeType {
		return string(s.public.Type), uuid.NullUUID{UUID: s.public.UUID, Valid: true}
	}
	return string(t), uuid.NullUUID{}
}

// isPublic reports whether the preset is made for the public singleton.
func (s *Store) isPublic(p rolepreset.RolePreset) bool {
	return p.ScopeType == s.public.Type && p.ScopeID != nil && *p.ScopeID == s.public.UUID
}
