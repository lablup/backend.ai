package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressGatewayGroupSearch is the page and the order of a search; the caller sets the filter.
func ingressGatewayGroupSearch(ctx context.Context, orderBy []*gen.IngressGatewayGroupOrderBy, args pageinput.Args) (ingressgatewaygroup.SearchInput, error) {
	var in ingressgatewaygroup.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressGatewayGroupOrders(orderBy)
	return in, nil
}

func ingressGatewayGroupFilter(f *gen.IngressGatewayGroupFilter) ingressgatewaygroup.Filter {
	if f == nil {
		return ingressgatewaygroup.Filter{}
	}
	out := ingressgatewaygroup.Filter{
		Name:      stringFilter(f.Name),
		IsDefault: f.IsDefault,
		CreatedAt: timeFilter(f.CreatedAt),
	}
	if p := f.Purpose; p != nil {
		out.Purpose = enumFilter[gen.IngressGatewayGroupPurpose, ingressgatewaygroup.Purpose](p.Equals, p.NotEquals, p.In, p.NotIn)
	}
	return out
}

func adminIngressGatewayGroupFilter(f *gen.AdminIngressGatewayGroupFilter) ingressgatewaygroup.Filter {
	if f == nil {
		return ingressgatewaygroup.Filter{}
	}
	out := ingressGatewayGroupFilter(&gen.IngressGatewayGroupFilter{Name: f.Name, Purpose: f.Purpose, IsDefault: f.IsDefault, CreatedAt: f.CreatedAt})
	for _, sub := range f.And {
		out.And = append(out.And, adminIngressGatewayGroupFilter(sub))
	}
	for _, sub := range f.Or {
		out.Or = append(out.Or, adminIngressGatewayGroupFilter(sub))
	}
	for _, sub := range f.Not {
		out.Not = append(out.Not, adminIngressGatewayGroupFilter(sub))
	}
	return out
}

func ingressGatewayGroupOrders(keys []*gen.IngressGatewayGroupOrderBy) []query.Order[ingressgatewaygroup.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingressgatewaygroup.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressgatewaygroup.OrderField
			dir   *gen.OrderDirection
		}{{ingressgatewaygroup.OrderName, k.Name}, {ingressgatewaygroup.OrderCreatedAt, k.CreatedAt}} {
			if e.dir != nil {
				out = append(out, query.Order[ingressgatewaygroup.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func ingressGatewayGroupPage(res query.Result[ingressgatewaygroup.IngressGatewayGroup]) *gen.IngressGatewayGroupPage {
	out := &gen.IngressGatewayGroupPage{Items: make([]*gen.IngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressGatewayGroupNode(v))
	}
	return out
}
