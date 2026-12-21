package permissionstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/permission/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Add gives permissions to one role. The caller needs UPDATE of the role. A pair outside the
// matrix is invalid input and a pair the role holds is in Failed with a conflict; the other
// pairs are created. At least one pair and at most permission.MaxItems.
func (s *Store) Add(ctx context.Context, in permission.AddInput) (permission.AddResult, error) {
	if err := permission.ValidateItems(errcode.Create, in.Items, 1); err != nil {
		return permission.AddResult{}, err
	}
	return pipeline.Write(ctx, s.env, addWrite{s: s, in: in})
}

// addWrite is the write of Add.
type addWrite struct {
	s  *Store
	in permission.AddInput
}

func (w addWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: permission.AddOperation(), ID: w.in.RoleID.Runtime()}
}

func (w addWrite) AuditTargets(permission.AddResult) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.RoleID.Runtime()}
}

func (w addWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (permission.AddResult, error) {
	locked, err := w.s.lockRole(ctx, tx, w.in.RoleID, errcode.Create)
	if err != nil {
		return permission.AddResult{}, err
	}
	if err := permission.CheckScope(errcode.Create, entity.Type(locked.ScopeType), w.in.Items); err != nil {
		return permission.AddResult{}, err
	}
	var out permission.AddResult
	for _, it := range w.in.Items {
		row, found, err := db.Optional(w.s.q.InsertRolePermission(ctx, tx, sqlgen.InsertRolePermissionParams{
			RoleID: w.in.RoleID, EntityType: it.EntityType, Permission: int16(it.Bit),
		}))
		if err != nil {
			return permission.AddResult{}, db.TranslateError(err, role.Type(), errcode.Create)
		}
		if !found {
			out.Failed = append(out.Failed, permission.Failure{EntityType: it.EntityType, Bit: it.Bit, Err: permission.Exists(errcode.Create, it)})
			continue
		}
		out.Successes = append(out.Successes, toPermission(row))
	}
	if err := w.s.touch(ctx, tx, w.in.RoleID); err != nil {
		return permission.AddResult{}, err
	}
	return out, nil
}

// lockRole locks the role that owns the permissions. A role that does not exist is not found,
// and a role of the source system is a conflict.
func (s *Store) lockRole(ctx context.Context, tx pgx.Tx, id entity.RoleID, op errcode.Operation) (sqlgen.LockPermissionRoleRow, error) {
	row, found, err := db.Optional(s.q.LockPermissionRole(ctx, tx, id))
	if err != nil {
		return row, db.TranslateError(err, role.Type(), op)
	}
	if !found {
		return row, errcode.NewEntity(role.Type(), op, errcode.NotFound).WithMsg(fmt.Sprintf("role %s does not exist", id))
	}
	if err := role.CheckSystem(op, role.Source(row.Source)); err != nil {
		return row, err
	}
	return row, nil
}

// touch moves `roles.updated_at`: every change of the permission list does.
func (s *Store) touch(ctx context.Context, tx pgx.Tx, id entity.RoleID) error {
	if _, err := s.q.TouchRolePermissions(ctx, tx, id); err != nil {
		return db.TranslateError(err, role.Type(), errcode.Update)
	}
	return nil
}

// Remove deletes permissions by id and answers each as it was before the removal. The caller
// needs UPDATE of the owner role of each; a permission that does not exist and one whose
// owner is refused fail alone, the same for a caller that is not a superadmin.
func (s *Store) Remove(ctx context.Context, idsIn []uuid.UUID) (permission.RemoveResult, error) {
	if err := permission.ValidateIDs(errcode.Update, idsIn); err != nil {
		return permission.RemoveResult{}, err
	}
	return pipeline.WriteBulk(ctx, s.env, removeWrite{s: s, ids: idsIn})
}

// removeWrite is the bulk write of Remove.
type removeWrite struct {
	s   *Store
	ids []uuid.UUID
}

func (removeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: permission.BulkRemoveOperation(), Kind: rbac.BulkFieldOwners}
}

func (w removeWrite) Items() []uuid.UUID { return w.ids }

func (removeWrite) Targets(uuid.UUID) []entity.RuntimeID { return nil }

// FieldOwners returns the owner role of each permission; a permission that does not exist has
// the zero owner.
func (w removeWrite) FieldOwners(ctx context.Context, tx pgx.Tx, items []uuid.UUID) ([]entity.RuntimeID, error) {
	rows, err := w.s.q.PermissionOwnerRoles(ctx, tx, items)
	if err != nil {
		return nil, db.TranslateError(err, role.Type(), errcode.Update)
	}
	owner := make(map[uuid.UUID]entity.RuntimeID, len(rows))
	for _, r := range rows {
		owner[r.ID] = r.RoleID.Runtime()
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		out[i] = owner[id]
	}
	return out, nil
}

func (w removeWrite) Write(ctx context.Context, tx pgx.Tx, id uuid.UUID) (permission.Permission, error) {
	row, found, err := db.Optional(w.s.q.GetPermission(ctx, tx, id))
	if err != nil {
		return permission.Permission{}, db.TranslateError(err, role.Type(), errcode.Update)
	}
	if !found {
		return permission.Permission{}, permission.Missing(errcode.Update, id)
	}
	if _, err := w.s.lockRole(ctx, tx, row.RoleID, errcode.Update); err != nil {
		return permission.Permission{}, err
	}
	if _, err := w.s.q.DeleteRolePermission(ctx, tx, id); err != nil {
		return permission.Permission{}, db.TranslateError(err, role.Type(), errcode.Update)
	}
	if err := w.s.touch(ctx, tx, row.RoleID); err != nil {
		return permission.Permission{}, err
	}
	return toPermission(sqlgen.Permission(row)), nil
}

// Replace makes the permissions of one role equal to the input: a pair the role does not hold is
// created, and a pair that is not in the input is removed, with its field rows. The caller needs
// UPDATE of the role. The role is locked, and a role whose updated_at is not expectedUpdatedAt is a
// conflict. The answer is the list after the replace.
func (s *Store) Replace(ctx context.Context, in permission.ReplaceInput) ([]permission.Permission, error) {
	if err := permission.ValidateItems(errcode.Update, in.Items, 0); err != nil {
		return nil, err
	}
	return pipeline.Write(ctx, s.env, replaceWrite{s: s, in: in})
}

// replaceWrite is the write of Replace.
type replaceWrite struct {
	s  *Store
	in permission.ReplaceInput
}

func (w replaceWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: permission.ReplaceOperation(), ID: w.in.RoleID.Runtime()}
}

func (w replaceWrite) AuditTargets([]permission.Permission) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.RoleID.Runtime()}
}

func (w replaceWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]permission.Permission, error) {
	locked, err := w.s.lockRole(ctx, tx, w.in.RoleID, errcode.Update)
	if err != nil {
		return nil, err
	}
	if exp := w.in.ExpectedUpdatedAt; exp != nil && !exp.Equal(locked.UpdatedAt.Time) {
		return nil, permission.Stale()
	}
	if err := permission.CheckScope(errcode.Update, entity.Type(locked.ScopeType), w.in.Items); err != nil {
		return nil, err
	}
	have, err := w.s.q.ListRolePermissions(ctx, tx, []uuid.UUID{w.in.RoleID.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, role.Type(), errcode.Update)
	}
	want := make(map[permission.Item]struct{}, len(w.in.Items))
	for _, it := range w.in.Items {
		want[it] = struct{}{}
	}
	held := make(map[permission.Item]struct{}, len(have))
	for _, h := range have {
		item := permission.Item{EntityType: h.EntityType, Bit: permission.Bit(h.Permission)}
		held[item] = struct{}{}
		if _, ok := want[item]; ok {
			continue
		}
		if _, err := w.s.q.DeleteRolePermission(ctx, tx, h.ID); err != nil {
			return nil, db.TranslateError(err, role.Type(), errcode.Update)
		}
	}
	for _, it := range w.in.Items {
		if _, ok := held[it]; ok {
			continue
		}
		if _, err := w.s.q.InsertRolePermission(ctx, tx, sqlgen.InsertRolePermissionParams{
			RoleID: w.in.RoleID, EntityType: it.EntityType, Permission: int16(it.Bit),
		}); err != nil {
			return nil, db.TranslateError(err, role.Type(), errcode.Update)
		}
	}
	if err := w.s.touch(ctx, tx, w.in.RoleID); err != nil {
		return nil, err
	}
	return w.s.listOf(ctx, tx, w.in.RoleID)
}

// listOf reads the permissions of one role, with their field paths.
func (s *Store) listOf(ctx context.Context, tx pgx.Tx, id entity.RoleID) ([]permission.Permission, error) {
	rows, err := s.q.ListRolePermissions(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return nil, db.TranslateError(err, role.Type(), errcode.Read)
	}
	out := make([]permission.Permission, len(rows))
	for i, r := range rows {
		out[i] = toPermission(sqlgen.Permission(r))
	}
	return out, s.attachFields(ctx, tx, out)
}

// attachFields reads the field paths of the permissions that are not for all fields.
func (s *Store) attachFields(ctx context.Context, tx pgx.Tx, in []permission.Permission) error {
	var partial []permission.Permission
	for _, p := range in {
		if !p.AllFields {
			partial = append(partial, p)
		}
	}
	if len(partial) == 0 {
		return nil
	}
	rows, err := s.q.ListPermissionFields(ctx, tx, ids(partial))
	if err != nil {
		return db.TranslateError(err, role.Type(), errcode.Read)
	}
	paths := make(map[uuid.UUID][]string, len(partial))
	for _, r := range rows {
		paths[r.PermissionID] = append(paths[r.PermissionID], r.Path)
	}
	for i := range in {
		in[i].FieldPaths = paths[in[i].ID]
	}
	return nil
}
