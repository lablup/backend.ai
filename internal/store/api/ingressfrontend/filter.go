package ingressfrontendstore

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingressfrontend.Filter] {
	return search.FilterSpec[ingressfrontend.Filter]{
		Fields: []search.Field[ingressfrontend.Filter]{
			func(f ingressfrontend.Filter) search.Cond { return idCond(f.ID) },
			search.UUIDField(schema.IngressFrontendsIngressGroupID, func(f ingressfrontend.Filter) *query.UUIDFilter { return f.IngressGroupID }),
			func(f ingressfrontend.Filter) search.Cond { return stateCond(f.State) },
			search.StringField(schema.IngressFrontendsSubdomain, func(f ingressfrontend.Filter) *query.StringFilter { return f.Subdomain }),
			func(f ingressfrontend.Filter) search.Cond {
				if f.Port == nil {
					return search.Cond{}
				}
				return search.Int(schema.IngressFrontendsPort, *f.Port)
			},
			search.TimeField(schema.IngressFrontendsCreatedAt, func(f ingressfrontend.Filter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingressfrontend.Filter) search.Nested[ingressfrontend.Filter] {
			return search.Nested[ingressfrontend.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// idCond is the condition of the id, a field id that search.UUIDField does not take.
func idCond(f *query.UUIDFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(id uuid.UUID) search.Cond {
		return search.Eq(schema.IngressFrontendsID, entity.NewFieldID[ingressfrontendid.Kind](id))
	}
	anyOf := func(ids []uuid.UUID) search.Cond {
		cs := make([]search.Cond, len(ids))
		for i, id := range ids {
			cs[i] = eq(id)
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

// stateCond is the condition of the state. A filter with no operator is invalid input, as an
// empty string filter is.
func stateCond(f *query.EnumFilter[ingressfrontend.State]) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(s ingressfrontend.State) search.Cond {
		return search.Eq(schema.IngressFrontendsState, string(s))
	}
	anyOf := func(states []ingressfrontend.State) search.Cond {
		cs := make([]search.Cond, len(states))
		for i, s := range states {
			cs[i] = eq(s)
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
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
