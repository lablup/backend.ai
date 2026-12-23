package metricchartstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterCond(f metricchart.Filter) (search.Cond, error) {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, valueCond(schema.MetricChartsID, uuidValues(*f.FieldID), false))
	}
	if f.UserID != nil {
		cs = append(cs, valueCond(schema.MetricChartsUserID, userValues(*f.UserID), false))
	}
	if f.TargetType != nil {
		cs = append(cs, valueCond(schema.MetricChartsTargetType, enumValues(*f.TargetType), false))
	}
	if f.TargetID != nil {
		cs = append(cs, valueCond(schema.MetricChartsTargetID, uuidValues(*f.TargetID), true))
	}
	if f.Source != nil {
		cs = append(cs, valueCond(schema.MetricChartsSource, enumValues(*f.Source), false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.MetricChartsName, *f.Name))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.MetricChartsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.MetricChartsUpdatedAt, *f.UpdatedAt))
	}
	nested := []struct {
		list []metricchart.Filter
		join func(...search.Cond) search.Cond
	}{
		{f.And, search.And},
		{f.Or, search.Or},
		{f.Not, func(cs ...search.Cond) search.Cond { return search.Not(search.Or(cs...)) }},
	}
	for _, n := range nested {
		if len(n.list) == 0 {
			continue
		}
		conds := make([]search.Cond, len(n.list))
		for i, c := range n.list {
			var err error
			if conds[i], err = filterCond(c); err != nil {
				return search.Cond{}, err
			}
		}
		cs = append(cs, n.join(conds...))
	}
	return search.And(cs...), nil
}

// values are the operators of a filter on a column of type T.
type values[T comparable] struct {
	equals, notEquals *T
	in, notIn         []T
}

func uuidValues(f query.UUIDFilter) values[uuid.UUID] {
	return values[uuid.UUID]{equals: f.Equals, notEquals: f.NotEquals, in: f.In, notIn: f.NotIn}
}

func userValues(f query.UUIDFilter) values[entity.UserID] {
	var v values[entity.UserID]
	if f.Equals != nil {
		id := entity.NewID[entity.UserKind](*f.Equals)
		v.equals = &id
	}
	if f.NotEquals != nil {
		id := entity.NewID[entity.UserKind](*f.NotEquals)
		v.notEquals = &id
	}
	for _, id := range f.In {
		v.in = append(v.in, entity.NewID[entity.UserKind](id))
	}
	for _, id := range f.NotIn {
		v.notIn = append(v.notIn, entity.NewID[entity.UserKind](id))
	}
	return v
}

func enumValues[D ~string](f query.EnumFilter[D]) values[string] {
	var v values[string]
	if f.Equals != nil {
		s := string(*f.Equals)
		v.equals = &s
	}
	if f.NotEquals != nil {
		s := string(*f.NotEquals)
		v.notEquals = &s
	}
	for _, x := range f.In {
		v.in = append(v.in, string(x))
	}
	for _, x := range f.NotIn {
		v.notIn = append(v.notIn, string(x))
	}
	return v
}

// valueCond turns the operators of v into a condition on col. A negation of a column that may be
// NULL matches the NULL rows too.
func valueCond[T comparable](col schema.Col[T], v values[T], nullable bool) search.Cond {
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	var cs []search.Cond
	if v.equals != nil {
		cs = append(cs, search.Eq(col, *v.equals))
	}
	if v.notEquals != nil {
		cs = append(cs, not(search.Eq(col, *v.notEquals)))
	}
	if v.in != nil {
		cs = append(cs, search.Or(eqs(col, v.in)...))
	}
	if v.notIn != nil {
		cs = append(cs, not(search.Or(eqs(col, v.notIn)...)))
	}
	return search.And(cs...)
}

func eqs[T comparable](col schema.Col[T], vs []T) []search.Cond {
	out := make([]search.Cond, len(vs))
	for i, v := range vs {
		out[i] = search.Eq(col, v)
	}
	return out
}
