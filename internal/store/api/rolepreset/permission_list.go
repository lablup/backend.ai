package rolepresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListPermissions reads one page of the permission presets under each preset of in.Presets in one
// statement: the filter, the page and the skip apply to each preset on its own. The permission is
// READ of each preset, and a preset the acting user may not read is in Failed with Forbidden.
func (s *Store) ListPermissions(ctx context.Context, in rolepreset.PermissionListInput) (rolepreset.PermissionLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, permissionListRead{s: s, in: in})
}

// permissionListRead is the read of ListPermissions.
type permissionListRead struct {
	s  *Store
	in rolepreset.PermissionListInput
}

func (permissionListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: rolepreset.ListPermissionsOperation()}
}

func (permissionListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r permissionListRead) Parents() []entity.RolePresetID { return r.in.Presets }

// Targets is empty: a permission preset has no end besides its preset.
func (permissionListRead) Targets(context.Context, pgx.Tx, []entity.RolePresetID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r permissionListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.RolePresetID, _ pipeline.Readable) ([]rolepreset.PermissionList, error) {
	pages, err := search.Partitioned(ctx, r.s.permSearcher, tx, search.Partition[rolepreset.PermissionPreset, entity.RolePresetID]{
		Parents:   parents,
		Column:    schema.RolePermissionPresetsRolePresetID,
		Query:     search.Query{Where: permissionCond(r.in.Filter), Page: r.in.Page, Columns: permissionColumns(), Skip: r.in.Skip},
		ParentKey: permissionPresetOwner{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]rolepreset.PermissionList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[rolepreset.PermissionPreset]{Items: []rolepreset.PermissionPreset{}}
		}
		out[i] = rolepreset.PermissionList{PresetID: p, Page: page}
	}
	return out, nil
}

// permissionPresetOwner names the preset of a permission preset row of a partitioned search.
type permissionPresetOwner struct{}

func (permissionPresetOwner) ParentOf(p rolepreset.PermissionPreset) entity.RolePresetID {
	return p.RolePresetID
}
