package datasourcestore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// uuids are the uuids of the ids.
func uuids[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

// idCond turns a UUID filter on the typed id column col into a condition.
func idCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
	one := func(id uuid.UUID) search.Cond { return search.Eq(col, entity.NewID[K](id)) }
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = one(id)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, one(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(one(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// signalCond turns a signal filter on the column col into a condition.
func signalCond(col schema.Col[string], f query.EnumFilter[datasource.Signal]) search.Cond {
	one := func(s datasource.Signal) search.Cond { return search.Eq(col, string(s)) }
	anyOf := func(list []datasource.Signal) search.Cond {
		cs := make([]search.Cond, len(list))
		for i, s := range list {
			cs[i] = one(s)
		}
		return search.Or(cs...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, one(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(one(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// conds maps each filter of a list to its condition.
func conds[F any](fs []F, cond func(F) search.Cond) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = cond(f)
	}
	return out
}

// logical appends the AND, OR and NOT lists of a filter to cs and joins them.
func logical[F any](cs []search.Cond, f logicalOf[F]) search.Cond {
	if f.and != nil {
		cs = append(cs, search.And(conds(f.and, f.cond)...))
	}
	if f.or != nil {
		cs = append(cs, search.Or(conds(f.or, f.cond)...))
	}
	if f.not != nil {
		cs = append(cs, search.Not(search.Or(conds(f.not, f.cond)...)))
	}
	return search.And(cs...)
}

type logicalOf[F any] struct {
	and, or, not []F
	cond         func(F) search.Cond
}

func sourceFilterCond(f datasource.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond[datasourceentity.Kind](schema.DataSourcesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.DataSourcesName, *f.Name))
	}
	if f.Signal != nil {
		cs = append(cs, signalCond(schema.DataSourcesSignal, *f.Signal))
	}
	if f.Kind != nil {
		cs = append(cs, search.Match(schema.DataSourcesKind, *f.Kind))
	}
	if f.IsDefault != nil {
		cs = append(cs, search.Eq(schema.DataSourcesIsDefault, *f.IsDefault))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DataSourcesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.DataSourcesUpdatedAt, *f.UpdatedAt))
	}
	return logical(cs, logicalOf[datasource.Filter]{and: f.And, or: f.Or, not: f.Not, cond: sourceFilterCond})
}

func linkFilterCond(f datasource.AgentFilter) search.Cond {
	var cs []search.Cond
	if f.DataSourceID != nil {
		cs = append(cs, idCond(schema.AgentDataSourcesDataSourceID, *f.DataSourceID))
	}
	if f.AgentID != nil {
		cs = append(cs, idCond(schema.AgentDataSourcesAgentID, *f.AgentID))
	}
	if f.Signal != nil {
		cs = append(cs, signalCond(schema.AgentDataSourcesSignal, *f.Signal))
	}
	return logical(cs, logicalOf[datasource.AgentFilter]{and: f.And, or: f.Or, not: f.Not, cond: linkFilterCond})
}
