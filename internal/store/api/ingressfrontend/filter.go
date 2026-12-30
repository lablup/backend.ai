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
			search.UUIDField(schema.IngressFrontendsIngressGatewayGroupID, func(f ingressfrontend.Filter) *query.UUIDFilter { return f.IngressGatewayGroupID }),
			func(f ingressfrontend.Filter) search.Cond { return enumCond(schema.IngressFrontendsState, f.State) },
			search.StringField(schema.IngressFrontendsSubdomain, func(f ingressfrontend.Filter) *query.StringFilter { return f.Subdomain }),
			func(f ingressfrontend.Filter) search.Cond {
				if f.Port == nil {
					return search.Cond{}
				}
				return search.Int(schema.IngressFrontendsPort, *f.Port)
			},
			search.TimeField(schema.IngressFrontendsCreatedAt, func(f ingressfrontend.Filter) *query.TimeFilter { return f.CreatedAt }),
			func(f ingressfrontend.Filter) search.Cond { return entityTypeCond(f.EntityType) },
			func(f ingressfrontend.Filter) search.Cond { return purposeCond(f.IngressGatewayGroupPurpose) },
		},
		Nested: func(f ingressfrontend.Filter) search.Nested[ingressfrontend.Filter] {
			return search.Nested[ingressfrontend.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

func ingressFilterSpec() search.FilterSpec[ingressfrontend.IngressFilter] {
	return search.FilterSpec[ingressfrontend.IngressFilter]{
		Fields: []search.Field[ingressfrontend.IngressFilter]{
			search.StringField(schema.IngressesEntityType, func(f ingressfrontend.IngressFilter) *query.StringFilter { return f.TargetEntityType }),
			func(f ingressfrontend.IngressFilter) search.Cond { return appNameCond(f.AppName) },
			func(f ingressfrontend.IngressFilter) search.Cond { return targetPortCond(f.TargetPort) },
			search.TimeField(schema.IngressesCreatedAt, func(f ingressfrontend.IngressFilter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingressfrontend.IngressFilter) search.Nested[ingressfrontend.IngressFilter] {
			return search.Nested[ingressfrontend.IngressFilter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// appNameCond is the condition of the app name, a column of the backend that may be NULL.
func appNameCond(f *query.StringFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	return ofBackend(search.MatchNullable(schema.IngressBackendsAppName, *f))
}

// targetPortCond is the condition of the target port, a column of the backend that may be NULL.
func targetPortCond(f *query.IntFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	return ofBackend(search.IntNullable(schema.IngressBackendsPort, *f))
}

// ofBackend matches the ingresses whose backend where holds on.
func ofBackend(where search.Cond) search.Cond {
	return search.Reach([]search.Link{{Child: schema.IngressBackendsIngressID, Parent: schema.IngressesID}}, where)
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

// entityTypeCond is the condition of the type of the target, a column of the backend.
func entityTypeCond(f *query.StringFilter) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	return search.Reach([]search.Link{{Child: schema.IngressBackendsIngressID, Parent: schema.IngressFrontendsIngressID}},
		search.Match(schema.IngressBackendsEntityType, *f))
}

// purposeCond is the condition of the purpose of the ingress gateway group.
func purposeCond(f *query.EnumFilter[ingressfrontend.GroupPurpose]) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	return search.Reach([]search.Link{{Child: schema.IngressGatewayGroupsID, Parent: schema.IngressFrontendsIngressGatewayGroupID}},
		enumCond(schema.IngressGatewayGroupsPurpose, f))
}

// enumCond is the condition of an enum column. A filter with no operator is invalid input, as an
// empty string filter is.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(v T) search.Cond {
		return search.Eq(col, string(v))
	}
	anyOf := func(values []T) search.Cond {
		cs := make([]search.Cond, len(values))
		for i, v := range values {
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
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
