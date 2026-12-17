package rolestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListByPreset reads one page of the roles made from each preset of in.Presets in one statement:
// the filter, the order, the page and the skip apply to each preset on its own. The permission is
// READ of each preset, and a preset the acting user may not read is in Failed with Forbidden. A
// role the acting user may not read is left out, as if it did not exist, before the page is cut.
func (s *Store) ListByPreset(ctx context.Context, in role.PresetRolesInput) (role.PresetRolesLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, presetListRead{s: s, in: in})
}

// presetListRead is the read of ListByPreset.
type presetListRead struct {
	s  *Store
	in role.PresetRolesInput
}

func (presetListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: role.ListByPresetOperation()}
}

func (presetListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r presetListRead) Parents() []entity.RolePresetID { return r.in.Presets }

func (r presetListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.RolePresetID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	found, err := r.s.q.ListRolesOfPresets(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, role.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r presetListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.RolePresetID, readable pipeline.Readable) ([]role.PresetRoles, error) {
	s := r.s
	q, err := s.searchQuery(role.SearchInput{Filter: r.in.Filter, Order: r.in.Order, Page: r.in.Page, Skip: r.in.Skip}, nil)
	if err != nil {
		return nil, err
	}
	if !readable.All {
		ids := make([]entity.RoleID, 0, len(readable.IDs))
		for _, id := range readable.IDs {
			v, err := entity.As[entity.RoleKind](id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, v)
		}
		q.Where = search.And(q.Where, search.In(schema.RolesID, ids))
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[role.Role, entity.RolePresetID]{
		Parents:   parents,
		Column:    schema.RolesRolePresetID,
		Query:     q,
		ParentKey: rolePreset{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]role.PresetRoles, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[role.Role]{Items: []role.Role{}}
		}
		out[i] = role.PresetRoles{PresetID: p, Page: page}
	}
	return out, nil
}

// rolePreset names the preset of a role row of a partitioned search.
type rolePreset struct{}

func (rolePreset) ParentOf(v role.Role) entity.RolePresetID {
	if v.RolePresetID == nil {
		return entity.RolePresetID{}
	}
	return *v.RolePresetID
}
