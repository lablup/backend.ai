package rolepresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/rolepreset/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// eachBatch calls fn with the roles made from the preset, rolepreset.PropagationBatch at a
// time, in the order of their ids.
func (s *Store) eachBatch(ctx context.Context, tx pgx.Tx, id entity.RolePresetID, fn func([]sqlgen.ListDerivedRolesRow) error) error {
	var after entity.RoleID
	for {
		rows, err := s.q.ListDerivedRoles(ctx, tx, sqlgen.ListDerivedRolesParams{
			RolePresetID: &id, After: after, Batch: rolepreset.PropagationBatch,
		})
		if err != nil {
			return db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		if len(rows) == 0 {
			return nil
		}
		if err := fn(rows); err != nil {
			return err
		}
		if len(rows) < rolepreset.PropagationBatch {
			return nil
		}
		after = rows[len(rows)-1].ID
	}
}

// propagateFields applies a change of the name, the template and autoAssign of a preset to the
// roles made from it.
func (s *Store) propagateFields(ctx context.Context, tx pgx.Tx, before, after rolepreset.RolePreset) error {
	rename := before.Name != after.Name || !equalTemplate(before.RoleNameTemplate, after.RoleNameTemplate)
	flag := before.AutoAssign != after.AutoAssign
	if !rename && !flag {
		return nil
	}
	return s.eachBatch(ctx, tx, after.ID, func(rows []sqlgen.ListDerivedRolesRow) error {
		ids := make([]uuid.UUID, len(rows))
		names := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ID.UUID()
			names[i] = rolepreset.RoleName(after, entity.RuntimeID{Type: entity.Type(r.ScopeType), UUID: r.ScopeID}, r.ScopeName)
		}
		if rename {
			if err := s.q.RenameRoles(ctx, tx, sqlgen.RenameRolesParams{Ids: ids, Names: names}); err != nil {
				return db.TranslateError(err, rolepreset.Type(), errcode.Update)
			}
		}
		if flag {
			if err := s.q.SetRolesAutoAssign(ctx, tx, sqlgen.SetRolesAutoAssignParams{AutoAssign: after.AutoAssign, Ids: ids}); err != nil {
				return db.TranslateError(err, rolepreset.Type(), errcode.Update)
			}
		}
		return nil
	})
}

// propagatePermissions makes the permissions of the roles made from the preset equal to the
// permission presets: a permission outside the preset is removed, also one added to a role by hand.
func (s *Store) propagatePermissions(ctx context.Context, tx pgx.Tx, id entity.RolePresetID) error {
	return s.eachBatch(ctx, tx, id, func(rows []sqlgen.ListDerivedRolesRow) error {
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID.UUID()
		}
		if err := s.q.DeletePermissionsOutsidePreset(ctx, tx, sqlgen.DeletePermissionsOutsidePresetParams{RoleIds: ids, RolePresetID: id}); err != nil {
			return db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		if err := s.q.InsertPresetPermissions(ctx, tx, sqlgen.InsertPresetPermissionsParams{RoleIds: ids, RolePresetID: id}); err != nil {
			return db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		if err := s.q.TouchRoles(ctx, tx, ids); err != nil {
			return db.TranslateError(err, rolepreset.Type(), errcode.Update)
		}
		return nil
	})
}

func equalTemplate(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
