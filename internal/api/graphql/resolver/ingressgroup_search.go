package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressGroupSearch is the page and the order of a search; the caller sets the filter.
func ingressGroupSearch(ctx context.Context, orderBy []*gen.IngressGroupOrderBy, args pageinput.Args) (ingressgroup.SearchInput, error) {
	var in ingressgroup.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressGroupOrders(orderBy)
	return in, nil
}

func ingressGroupFilter(f *gen.IngressGroupFilter) ingressgroup.Filter {
	if f == nil {
		return ingressgroup.Filter{}
	}
	out := ingressgroup.Filter{
		Name:      stringFilter(f.Name),
		IsDefault: f.IsDefault,
		CreatedAt: timeFilter(f.CreatedAt),
	}
	if p := f.Purpose; p != nil {
		out.Purpose = enumFilter[gen.IngressGroupPurpose, ingressgroup.Purpose](p.Equals, p.NotEquals, p.In, p.NotIn)
	}
	return out
}

func adminIngressGroupFilter(f *gen.AdminIngressGroupFilter) ingressgroup.Filter {
	if f == nil {
		return ingressgroup.Filter{}
	}
	out := ingressGroupFilter(&gen.IngressGroupFilter{Name: f.Name, Purpose: f.Purpose, IsDefault: f.IsDefault, CreatedAt: f.CreatedAt})
	for _, sub := range f.And {
		out.And = append(out.And, adminIngressGroupFilter(sub))
	}
	for _, sub := range f.Or {
		out.Or = append(out.Or, adminIngressGroupFilter(sub))
	}
	for _, sub := range f.Not {
		out.Not = append(out.Not, adminIngressGroupFilter(sub))
	}
	return out
}

func ingressGroupOrders(keys []*gen.IngressGroupOrderBy) []query.Order[ingressgroup.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingressgroup.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressgroup.OrderField
			dir   *gen.OrderDirection
		}{{ingressgroup.OrderName, k.Name}, {ingressgroup.OrderCreatedAt, k.CreatedAt}} {
			if e.dir != nil {
				out = append(out, query.Order[ingressgroup.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func ingressGroupPage(res query.Result[ingressgroup.IngressGroup]) *gen.IngressGroupPage {
	out := &gen.IngressGroupPage{Items: make([]*gen.IngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressGroupNode(v))
	}
	return out
}
