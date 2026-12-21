package rolepresetstore

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AddPermissions gives permission presets to one preset. The caller needs UPDATE of the preset.
// A pair outside the matrix is invalid input and a pair the preset holds is in Failed with a
// conflict. The roles made from the preset get the same permissions in the transaction.
func (s *Store) AddPermissions(ctx context.Context, id entity.RolePresetID, items []rolepreset.PermissionItem) (rolepreset.AddResult, error) {
	if err := permission.ValidateItems(errcode.Create, toItems(items), 1); err != nil {
		return rolepreset.AddResult{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, addWrite{s: s, id: id, items: items})
}

type addWrite struct {
	s     *Store
	id    entity.RolePresetID
	items []rolepreset.PermissionItem
}

func (w addWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: rolepreset.PermissionAddOperation(), ID: w.id.Runtime()}
}

func (w addWrite) AuditTargets(rolepreset.AddResult) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

func (w addWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (rolepreset.AddResult, error) {
	scopeType, err := w.s.lockPreset(ctx, tx, w.id, errcode.Create)
	if err != nil {
		return rolepreset.AddResult{}, err
	}
	if err := permission.CheckScope(errcode.Create, scopeType, toItems(w.items)); err != nil {
		return rolepreset.AddResult{}, err
	}
	var out rolepreset.AddResult
	for _, it := range w.items {
		row, found, err := db.Optional(w.s.q.InsertRolePresetPermission(ctx, tx, sqlgen.InsertRolePresetPermissionParams{
			RolePresetID: w.id, EntityType: it.EntityType, Permission: int16(it.Bit),
		}))
		if err != nil {
			return rolepreset.AddResult{}, db.TranslateError(err, rolepreset.Type(), errcode.Create)
		}
		if !found {
			out.Failed = append(out.Failed, rolepreset.Failure{EntityType: it.EntityType, Bit: it.Bit, Err: rolepreset.Exists(it)})
			continue
		}
		out.Successes = append(out.Successes, toPermissionPreset(row))
	}
	return out, w.s.afterChange(ctx, tx, w.id)
}

// lockPreset locks the preset that owns permission presets.
// It returns the stored scope type of the preset.
func (s *Store) lockPreset(ctx context.Context, tx pgx.Tx, id entity.RolePresetID, op errcode.Operation) (entity.Type, error) {
	cur, found, err := db.Optional(s.q.LockRolePreset(ctx, tx, id))
	if err != nil {
		return "", db.TranslateError(err, rolepreset.Type(), op)
	}
	if !found {
		return "", errcode.NewEntity(rolepreset.Type(), op, errcode.NotFound).WithMsg(fmt.Sprintf("role preset %s does not exist", id))
	}
	return entity.Type(cur.ScopeType), nil
}

// afterChange touches the preset and passes its permission presets to the roles made from it.
func (s *Store) afterChange(ctx context.Context, tx pgx.Tx, id entity.RolePresetID) error {
	if _, err := s.q.TouchRolePreset(ctx, tx, id); err != nil {
		return db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	return s.propagatePermissions(ctx, tx, id)
}

// RemovePermissions deletes permission presets by id. The caller needs UPDATE of the owner
// preset of each; one that does not exist and one whose owner is refused fail alone.
func (s *Store) RemovePermissions(ctx context.Context, ids []uuid.UUID) (rolepreset.RemoveResult, error) {
	if err := permission.ValidateIDs(errcode.Update, ids); err != nil {
		return rolepreset.RemoveResult{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, &removeWrite{s: s, ids: ids})
}

type removeWrite struct {
	s   *Store
	ids []uuid.UUID
}

func (*removeWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: rolepreset.PermissionRemoveOperation(), Kind: rbac.BulkFieldOwners}
}

func (w *removeWrite) Items() []uuid.UUID { return w.ids }

func (*removeWrite) Targets(uuid.UUID) []entity.RuntimeID { return nil }

// FieldOwners returns the owner preset of each permission preset in one read; one that does not
// exist has the zero owner.
func (w *removeWrite) FieldOwners(ctx context.Context, tx pgx.Tx, items []uuid.UUID) ([]entity.RuntimeID, error) {
	rows, err := w.s.q.ListRolePresetPermissionOwners(ctx, tx, items)
	if err != nil {
		return nil, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	owner := make(map[uuid.UUID]entity.RolePresetID, len(rows))
	for _, r := range rows {
		owner[r.ID] = r.RolePresetID
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range items {
		if p, ok := owner[id]; ok {
			out[i] = p.Runtime()
		}
	}
	return out, nil
}

func (w *removeWrite) Write(ctx context.Context, tx pgx.Tx, id uuid.UUID) (rolepreset.PermissionPreset, error) {
	row, found, err := db.Optional(w.s.q.GetRolePresetPermission(ctx, tx, id))
	if err != nil {
		return rolepreset.PermissionPreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	if !found {
		return rolepreset.PermissionPreset{}, rolepreset.Missing(id)
	}
	if _, err := w.s.lockPreset(ctx, tx, row.RolePresetID, errcode.Update); err != nil {
		return rolepreset.PermissionPreset{}, err
	}
	if _, err := w.s.q.DeleteRolePresetPermission(ctx, tx, id); err != nil {
		return rolepreset.PermissionPreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	return toPermissionPreset(row), w.s.afterChange(ctx, tx, row.RolePresetID)
}

// ReplacePermissions makes the permission presets of one preset equal to items. The preset is
// locked and a preset whose updated_at is not expectedUpdatedAt is a conflict. The roles made
// from the preset are made equal in the transaction. The answer is the preset after the change.
func (s *Store) ReplacePermissions(ctx context.Context, id entity.RolePresetID, items []rolepreset.PermissionItem, expected *time.Time) (rolepreset.RolePreset, error) {
	if err := permission.ValidateItems(errcode.Update, toItems(items), 0); err != nil {
		return rolepreset.RolePreset{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, replaceWrite{s: s, id: id, items: items, expected: expected})
}

type replaceWrite struct {
	s        *Store
	id       entity.RolePresetID
	items    []rolepreset.PermissionItem
	expected *time.Time
}

func (w replaceWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: rolepreset.PermissionReplaceOperation(), ID: w.id.Runtime()}
}

func (w replaceWrite) AuditTargets(rolepreset.RolePreset) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

func (w replaceWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (rolepreset.RolePreset, error) {
	cur, found, err := db.Optional(w.s.q.LockRolePreset(ctx, tx, w.id))
	if err != nil {
		return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	if !found {
		return rolepreset.RolePreset{}, errcode.NewEntity(rolepreset.Type(), errcode.Update, errcode.NotFound).WithMsg("the role preset does not exist")
	}
	if w.expected != nil && !w.expected.Equal(cur.UpdatedAt.Time) {
		return rolepreset.RolePreset{}, rolepreset.Stale()
	}
	if err := permission.CheckScope(errcode.Update, entity.Type(cur.ScopeType), toItems(w.items)); err != nil {
		return rolepreset.RolePreset{}, err
	}
	if _, err := w.s.syncPermissions(ctx, tx, w.id, w.items); err != nil {
		return rolepreset.RolePreset{}, err
	}
	if err := w.s.afterChange(ctx, tx, w.id); err != nil {
		return rolepreset.RolePreset{}, err
	}
	after, err := w.s.q.GetRolePreset(ctx, tx, w.id)
	if err != nil {
		return rolepreset.RolePreset{}, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	return toPreset(after), nil
}

// syncPermissions makes the permission presets of the locked preset equal to items and reports
// whether it changed any. A pair the preset holds is left as it is.
func (s *Store) syncPermissions(ctx context.Context, tx pgx.Tx, id entity.RolePresetID, items []rolepreset.PermissionItem) (bool, error) {
	have, err := s.q.ListRolePresetPermissions(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return false, db.TranslateError(err, rolepreset.Type(), errcode.Update)
	}
	want := make(map[rolepreset.PermissionItem]struct{}, len(items))
	for _, it := range items {
		want[it] = struct{}{}
	}
	changed := false
	held := make(map[rolepreset.PermissionItem]struct{}, len(have))
	for _, h := range have {
		item := rolepreset.PermissionItem{EntityType: h.EntityType, Bit: rbacBit(h.Permission)}
		held[item] = struct{}{}
		if _, ok := want[item]; ok {
			continue
		}
		if _, err := s.q.DeleteRolePresetPermission(ctx, tx, h.ID); err != nil {
			return false, db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		changed = true
	}
	for _, it := range items {
		if _, ok := held[it]; ok {
			continue
		}
		if _, err := s.q.InsertRolePresetPermission(ctx, tx, sqlgen.InsertRolePresetPermissionParams{
			RolePresetID: id, EntityType: it.EntityType, Permission: int16(it.Bit),
		}); err != nil {
			return false, db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		changed = true
	}
	return changed, nil
}

// SearchPermissions searches the permission presets of the presets in scopes. The caller needs
// READ of every preset; a caller that may read the presets as a whole needs none.
func (s *Store) SearchPermissions(ctx context.Context, scopes []entity.RolePresetID, in rolepreset.PermissionSearchInput) (query.Result[rolepreset.PermissionPreset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, permissionSearch{s: s, scopes: scopes, in: in})
}

type permissionSearch struct {
	s      *Store
	scopes []entity.RolePresetID
	in     rolepreset.PermissionSearchInput
}

func (r permissionSearch) Requirement() rbac.Requirement {
	owners := make([]rbac.SingleRequirement, len(r.scopes))
	for i, id := range r.scopes {
		owners[i] = rbac.SingleRequirement{Op: rolepreset.PermissionReadOperation(), ID: id.Runtime()}
	}
	return rbac.FieldRequirement{Owners: owners, Global: rolepreset.SearchOperation()}
}

func (permissionSearch) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r permissionSearch) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[rolepreset.PermissionPreset], error) {
	ids := make([]entity.RuntimeID, len(r.scopes))
	for i, id := range r.scopes {
		ids[i] = id.Runtime()
	}
	q := search.Query{Where: permissionCond(r.in.Filter), Page: r.in.Page, Columns: permissionColumns(), Skip: r.in.Skip}
	return r.s.permSearcher.Scoped(ctx, tx, ids, q)
}

func toItems(in []rolepreset.PermissionItem) []permission.Item {
	out := make([]permission.Item, len(in))
	for i, it := range in {
		out[i] = permission.Item{EntityType: it.EntityType, Bit: it.Bit}
	}
	return out
}
