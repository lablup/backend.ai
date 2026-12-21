package rolepresetstore

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Seed makes the preset of a seed file: it creates the preset of in.Name and in.ScopeType, or
// makes the preset that exists equal to in (the fields, the permission presets, a soft deleted
// preset ready again). It runs the checks of Create, the template, the scope type and the
// permission matrix, and the permissions go in lists of permission.MaxItems: the first list with
// the create and the rest the way AddPermissions adds them, so a preset of more than that has
// the same rows an API client makes with several requests. A second run with the same input
// changes nothing. It runs as the worker (pipeline.WriteAsWorker): the caller has no acting user,
// no gate decision or audit entry is made, and the proof of the caller is the access to the
// database. A preset of the public scope type gets its role in the public singleton.
func (s *Store) Seed(ctx context.Context, in rolepreset.CreateInput) (rolepreset.SeedResult, error) {
	return pipeline.WriteAsWorker(ctx, s.std.Pipeline, seedWrite{s: s, in: in})
}

type seedWrite struct {
	s  *Store
	in rolepreset.CreateInput
}

func (w seedWrite) Write(ctx context.Context, tx pgx.Tx) (rolepreset.SeedResult, error) {
	if err := ValidateSeed(w.in); err != nil {
		return rolepreset.SeedResult{}, err
	}
	items := sortedItems(w.in.Permissions)
	lists := slices.Collect(slices.Chunk(items, permission.MaxItems))
	scopeType, scopeID := w.s.storedScope(w.in.ScopeType)
	cur, found, err := db.Optional(w.s.q.LockRolePresetByName(ctx, tx, sqlgen.LockRolePresetByNameParams{
		Name: w.in.Name, ScopeType: scopeType, ScopeID: scopeID,
	}))
	if err != nil {
		return rolepreset.SeedResult{}, db.TranslateError(err, rolepreset.Type(), errcode.Create)
	}
	if !found {
		return w.create(ctx, tx, items, lists)
	}
	return w.align(ctx, tx, toPreset(sqlgen.GetRolePresetRow(cur)), items)
}

// create makes the preset with the first list and adds the other lists.
func (w seedWrite) create(ctx context.Context, tx pgx.Tx, items []rolepreset.PermissionItem, lists [][]rolepreset.PermissionItem) (rolepreset.SeedResult, error) {
	in := w.in
	in.Permissions = nil
	if len(lists) > 0 {
		in.Permissions = lists[0]
	}
	p, err := row.Create(ctx, w.s.std.Graph, tx, createSpec{s: w.s, in: in})
	if err != nil {
		return rolepreset.SeedResult{}, err
	}
	if len(lists) > 1 {
		if _, err := w.s.syncPermissions(ctx, tx, p.ID, items); err != nil {
			return rolepreset.SeedResult{}, err
		}
		if err := w.s.afterChange(ctx, tx, p.ID); err != nil {
			return rolepreset.SeedResult{}, err
		}
	}
	return w.result(ctx, tx, rolepreset.SeedResult{Preset: p, Created: true, Changed: true})
}

// align makes the preset that exists equal to the seed and changes nothing that is equal.
func (w seedWrite) align(ctx context.Context, tx pgx.Tx, before rolepreset.RolePreset, items []rolepreset.PermissionItem) (rolepreset.SeedResult, error) {
	changed := false
	if before.State == lifecycle.StateDeleted {
		if _, err := w.s.q.RestoreRolePreset(ctx, tx, before.ID); err != nil {
			return rolepreset.SeedResult{}, db.TranslateError(err, rolepreset.Type(), errcode.Restore)
		}
		changed = true
	}
	if in := w.fieldChange(before); !in.IsEmpty() {
		if _, err := row.Update(ctx, tx, updateSpec{s: w.s, id: before.ID, in: in}); err != nil {
			return rolepreset.SeedResult{}, err
		}
		changed = true
	}
	moved, err := w.s.syncPermissions(ctx, tx, before.ID, items)
	if err != nil {
		return rolepreset.SeedResult{}, err
	}
	if moved {
		if err := w.s.afterChange(ctx, tx, before.ID); err != nil {
			return rolepreset.SeedResult{}, err
		}
		changed = true
	}
	return w.result(ctx, tx, rolepreset.SeedResult{Preset: before, Changed: changed})
}

// fieldChange is the update that makes the fields of before equal to the seed.
func (w seedWrite) fieldChange(before rolepreset.RolePreset) rolepreset.UpdateInput {
	out := rolepreset.UpdateInput{RoleNameTemplate: patch.Omit[string]()}
	switch {
	case w.in.RoleNameTemplate == nil && before.RoleNameTemplate != nil:
		out.RoleNameTemplate = patch.Null[string]()
	case w.in.RoleNameTemplate != nil && !equalTemplate(w.in.RoleNameTemplate, before.RoleNameTemplate):
		out.RoleNameTemplate = patch.Set(*w.in.RoleNameTemplate)
	}
	if w.in.AutoAssign != before.AutoAssign {
		out.AutoAssign = &w.in.AutoAssign
	}
	if w.in.AutoAssignToOwner != before.AutoAssignToOwner {
		out.AutoAssignToOwner = &w.in.AutoAssignToOwner
	}
	return out
}

// result reads the preset after the seed into res, and makes the role of a public preset when it
// has none.
func (w seedWrite) result(ctx context.Context, tx pgx.Tx, res rolepreset.SeedResult) (rolepreset.SeedResult, error) {
	if w.s.isPublic(res.Preset) {
		ps := graph.PresetScope{Preset: res.Preset.ID, Scope: w.s.public}
		if err := w.s.std.Graph.ProvisionPresetRole(ctx, tx, ps, graph.RoleTemplate{ScopeName: publicScopeName}); err != nil {
			return rolepreset.SeedResult{}, err
		}
	}
	got, err := w.s.q.GetRolePreset(ctx, tx, res.Preset.ID)
	if err != nil {
		return rolepreset.SeedResult{}, db.TranslateError(err, rolepreset.Type(), errcode.Read)
	}
	res.Preset = toPreset(got)
	return res, nil
}

// sortedItems returns a copy of items in the order of the entity type and the operation.
func sortedItems(items []rolepreset.PermissionItem) []rolepreset.PermissionItem {
	out := slices.Clone(items)
	slices.SortFunc(out, func(a, b rolepreset.PermissionItem) int {
		if c := strings.Compare(a.EntityType, b.EntityType); c != 0 {
			return c
		}
		return int(a.Bit) - int(b.Bit)
	})
	return out
}

// ValidateSeed checks a preset of a seed file with the checks of a create: the fields, no pair
// named twice, and each list of permission.MaxItems pairs in the matrix. The permissions of a
// seed may be more than one request takes.
func ValidateSeed(in rolepreset.CreateInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	items := sortedItems(in.Permissions)
	for i := 1; i < len(items); i++ {
		if items[i] == items[i-1] {
			return errcode.NewEntity(rolepreset.Type(), errcode.Create, errcode.InvalidInput).
				WithMsg(fmt.Sprintf("%q and operation %d are named twice", items[i].EntityType, items[i].Bit))
		}
	}
	for list := range slices.Chunk(items, permission.MaxItems) {
		if err := permission.ValidateItems(errcode.Create, toItems(list), 0); err != nil {
			return err
		}
	}
	if err := permission.CheckScope(errcode.Create, entity.Type(in.ScopeType), toItems(items)); err != nil {
		return err
	}
	return nil
}
