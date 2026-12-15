package appconfigstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func definitionFilterCond(f appconfig.DefinitionFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.AppConfigDefinitionsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.AppConfigDefinitionsName, *f.Name))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigDefinitionsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigDefinitionsUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(definitionFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(definitionFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(definitionFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func definitionFilterConds(fs []appconfig.DefinitionFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = definitionFilterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column col into a condition.
func uuidCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	id := entity.NewID[K]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds[K entity.Kind](col schema.Col[entity.ID[K]], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[K](id))
	}
	return out
}

func allowListFilterCond(f appconfig.AllowListItemFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.AppConfigAllowListID, *f.EntityID))
	}
	if f.DefinitionID != nil {
		cs = append(cs, uuidCond(schema.AppConfigAllowListDefinitionID, *f.DefinitionID))
	}
	if f.ScopeType != nil {
		cs = append(cs, scopeTypeCond(*f.ScopeType))
	}
	if f.Rank != nil {
		if f.Rank.Equals != nil {
			cs = append(cs, search.Eq(schema.AppConfigAllowListRank, *f.Rank.Equals))
		}
		if f.Rank.NotEquals != nil {
			cs = append(cs, search.Not(search.Eq(schema.AppConfigAllowListRank, *f.Rank.NotEquals)))
		}
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigAllowListCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigAllowListUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(allowListFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allowListFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allowListFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func allowListFilterConds(fs []appconfig.AllowListItemFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = allowListFilterCond(f)
	}
	return out
}

// scopeTypeCond turns a scope type filter into a condition on the scope_type column.
func scopeTypeCond(f query.EnumFilter[appconfig.ScopeType]) search.Cond {
	col := schema.AppConfigAllowListScopeType
	anyOf := func(vs []appconfig.ScopeType) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func fragmentFilterCond(f appconfig.FragmentFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.AppConfigFragmentsID, *f.EntityID))
	}
	if f.DefinitionID != nil {
		cs = append(cs, uuidCond(schema.AppConfigFragmentsDefinitionID, *f.DefinitionID))
	}
	if f.ScopeType != nil {
		cs = append(cs, enumCond(schema.AppConfigFragmentsScopeType, *f.ScopeType))
	}
	if f.ScopeID != nil {
		cs = append(cs, rawUUIDCond(schema.AppConfigFragmentsScopeID, *f.ScopeID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigFragmentsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.AppConfigFragmentsUpdatedAt, *f.UpdatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(fragmentFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(fragmentFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(fragmentFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func fragmentFilterConds(fs []appconfig.FragmentFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = fragmentFilterCond(f)
	}
	return out
}

// rawUUIDCond turns a UUID filter on a plain uuid column into a condition.
func rawUUIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *f.NotEquals)))
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, id)
		}
		return search.Or(out...)
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// enumCond turns a scope type filter on col into a condition.
func enumCond(col schema.Col[string], f query.EnumFilter[appconfig.ScopeType]) search.Cond {
	anyOf := func(vs []appconfig.ScopeType) search.Cond {
		cs := make([]search.Cond, len(vs))
		for i, v := range vs {
			cs[i] = search.Eq(col, string(v))
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
