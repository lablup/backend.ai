package ingressgatewaygroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingressgatewaygroup.Filter] {
	return search.FilterSpec[ingressgatewaygroup.Filter]{
		Fields: []search.Field[ingressgatewaygroup.Filter]{
			search.StringField(schema.IngressGatewayGroupsName, func(f ingressgatewaygroup.Filter) *query.StringFilter { return f.Name }),
			func(f ingressgatewaygroup.Filter) search.Cond { return purposeCond(f.Purpose) },
			func(f ingressgatewaygroup.Filter) search.Cond {
				if f.IsDefault == nil {
					return search.Cond{}
				}
				return search.Eq(schema.IngressGatewayGroupsIsDefault, *f.IsDefault)
			},
			search.TimeField(schema.IngressGatewayGroupsCreatedAt, func(f ingressgatewaygroup.Filter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingressgatewaygroup.Filter) search.Nested[ingressgatewaygroup.Filter] {
			return search.Nested[ingressgatewaygroup.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// purposeCond is the condition of the purpose. A filter with no operator is invalid input, as
// an empty string filter is.
func purposeCond(f *query.EnumFilter[ingressgatewaygroup.Purpose]) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(p ingressgatewaygroup.Purpose) search.Cond {
		return search.Eq(schema.IngressGatewayGroupsPurpose, string(p))
	}
	anyOf := func(ps []ingressgatewaygroup.Purpose) search.Cond {
		cs := make([]search.Cond, len(ps))
		for i, p := range ps {
			cs[i] = eq(p)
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
