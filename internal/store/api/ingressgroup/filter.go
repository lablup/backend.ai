package ingressgroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func filterSpec() search.FilterSpec[ingressgroup.Filter] {
	return search.FilterSpec[ingressgroup.Filter]{
		Fields: []search.Field[ingressgroup.Filter]{
			search.StringField(schema.IngressGroupsName, func(f ingressgroup.Filter) *query.StringFilter { return f.Name }),
			func(f ingressgroup.Filter) search.Cond { return purposeCond(f.Purpose) },
			func(f ingressgroup.Filter) search.Cond {
				if f.IsDefault == nil {
					return search.Cond{}
				}
				return search.Eq(schema.IngressGroupsIsDefault, *f.IsDefault)
			},
			search.TimeField(schema.IngressGroupsCreatedAt, func(f ingressgroup.Filter) *query.TimeFilter { return f.CreatedAt }),
		},
		Nested: func(f ingressgroup.Filter) search.Nested[ingressgroup.Filter] {
			return search.Nested[ingressgroup.Filter]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// purposeCond is the condition of the purpose. A filter with no operator is invalid input, as
// an empty string filter is.
func purposeCond(f *query.EnumFilter[ingressgroup.Purpose]) search.Cond {
	if f == nil {
		return search.Cond{}
	}
	eq := func(p ingressgroup.Purpose) search.Cond { return search.Eq(schema.IngressGroupsPurpose, string(p)) }
	anyOf := func(ps []ingressgroup.Purpose) search.Cond {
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
