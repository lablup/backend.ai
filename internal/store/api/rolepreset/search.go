package rolepresetstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func withDefaultState(f rolepreset.Filter) search.Cond {
	where := filterCond(f)
	if f.HasState() {
		return where
	}
	return search.And(where, search.Eq(schema.RolePresetsState, string(lifecycle.StateReady)))
}

func filterCond(f rolepreset.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, presetIDConds(f.EntityID)...)
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.RolePresetsName, *f.Name))
	}
	if f.ScopeType != nil {
		cs = append(cs, search.Match(schema.RolePresetsScopeType, *f.ScopeType))
	}
	if f.ScopeID != nil {
		cs = append(cs, uuidConds(schema.RolePresetsScopeID, f.ScopeID)...)
	}
	if f.AutoAssign != nil {
		cs = append(cs, search.Eq(schema.RolePresetsAutoAssign, *f.AutoAssign))
	}
	if f.AutoAssignToOwner != nil {
		cs = append(cs, search.Eq(schema.RolePresetsAutoAssignToOwner, *f.AutoAssignToOwner))
	}
	if f.State != nil {
		cs = append(cs, stateCond(f.State))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RolePresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.RolePresetsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(rolepreset.Type(), *f.Labels))
	}
	for _, e := range []struct {
		list []rolepreset.Filter
		wrap func(...search.Cond) search.Cond
	}{
		{f.And, search.And},
		{f.Or, search.Or},
		{f.Not, func(c ...search.Cond) search.Cond { return search.Not(search.Or(c...)) }},
	} {
		if e.list == nil {
			continue
		}
		sub := make([]search.Cond, len(e.list))
		for i, n := range e.list {
			sub[i] = filterCond(n)
		}
		cs = append(cs, e.wrap(sub...))
	}
	return search.And(cs...)
}

func stateCond(f *query.EnumFilter[lifecycle.State]) search.Cond {
	eq := func(v lifecycle.State) search.Cond { return search.Eq(schema.RolePresetsState, string(v)) }
	anyOf := func(vs []lifecycle.State) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = eq(v)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, eq(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(eq(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

func presetIDConds(f *query.UUIDFilter) []search.Cond {
	id := entity.NewID[entity.RolePresetKind]
	ids := func(vs []uuid.UUID) []entity.RolePresetID {
		out := make([]entity.RolePresetID, len(vs))
		for i, v := range vs {
			out[i] = id(v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(schema.RolePresetsID, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(schema.RolePresetsID, search.Eq(schema.RolePresetsID, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(schema.RolePresetsID, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(schema.RolePresetsID, search.In(schema.RolePresetsID, ids(f.NotIn))))
	}
	return cs
}

func permissionPresetIDConds(f *query.UUIDFilter) []search.Cond {
	col := schema.RolePermissionPresetsRolePresetID
	id := entity.NewID[entity.RolePresetKind]
	ids := func(vs []uuid.UUID) []entity.RolePresetID {
		out := make([]entity.RolePresetID, len(vs))
		for i, v := range vs {
			out[i] = id(v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.In(col, ids(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.In(col, ids(f.NotIn))))
	}
	return cs
}

func uuidConds(col schema.Col[uuid.UUID], f *query.UUIDFilter) []search.Cond {
	eqs := func(vs []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = search.Eq(col, v)
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, search.Or(eqs(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(eqs(f.NotIn)...)))
	}
	return cs
}

func permissionCond(f rolepreset.PermissionFilter) search.Cond {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, uuidConds(schema.RolePermissionPresetsID, f.FieldID)...)
	}
	if f.PresetID != nil {
		cs = append(cs, permissionPresetIDConds(f.PresetID)...)
	}
	if f.EntityType != nil {
		cs = append(cs, search.Match(schema.RolePermissionPresetsEntityType, *f.EntityType))
	}
	if f.Bit != nil {
		bit := func(v int) search.Cond { return search.Eq(schema.RolePermissionPresetsPermission, int16(v)) }
		anyOf := func(vs []int) search.Cond {
			cs := make([]search.Cond, len(vs))
			for i, v := range vs {
				cs[i] = bit(v)
			}
			return search.Or(cs...)
		}
		if f.Bit.Equals != nil {
			cs = append(cs, bit(*f.Bit.Equals))
		}
		if f.Bit.NotEquals != nil {
			cs = append(cs, search.Not(bit(*f.Bit.NotEquals)))
		}
		if f.Bit.In != nil {
			cs = append(cs, anyOf(f.Bit.In))
		}
		if f.Bit.NotIn != nil {
			cs = append(cs, search.Not(anyOf(f.Bit.NotIn)))
		}
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RolePermissionPresetsCreatedAt, *f.CreatedAt))
	}
	return search.And(cs...)
}
