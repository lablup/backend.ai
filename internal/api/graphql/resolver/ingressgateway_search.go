package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressGatewaySearch is the page and the order of a search; the caller sets the filter.
func ingressGatewaySearch(ctx context.Context, orderBy []*gen.IngressGatewayOrderBy, args pageinput.Args) (ingressgateway.SearchInput, error) {
	var in ingressgateway.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressGatewayOrders(orderBy)
	return in, nil
}

func ingressGatewayFilter(f *gen.IngressGatewayFilter) ingressgateway.Filter {
	if f == nil {
		return ingressgateway.Filter{}
	}
	return ingressgateway.Filter{
		IngressGatewayGroupID:  uuidFilter(f.IngressGatewayGroupID),
		ExecutionEnvironmentID: uuidFilter(f.ExecutionEnvironmentID),
		GatewayName:            stringFilter(f.GatewayName),
		CreatedAt:              timeFilter(f.CreatedAt),
	}
}

func adminIngressGatewayFilter(f *gen.AdminIngressGatewayFilter) ingressgateway.Filter {
	if f == nil {
		return ingressgateway.Filter{}
	}
	out := ingressGatewayFilter(&gen.IngressGatewayFilter{
		IngressGatewayGroupID: f.IngressGatewayGroupID, ExecutionEnvironmentID: f.ExecutionEnvironmentID,
		GatewayName: f.GatewayName, CreatedAt: f.CreatedAt,
	})
	for _, sub := range f.And {
		out.And = append(out.And, adminIngressGatewayFilter(sub))
	}
	for _, sub := range f.Or {
		out.Or = append(out.Or, adminIngressGatewayFilter(sub))
	}
	for _, sub := range f.Not {
		out.Not = append(out.Not, adminIngressGatewayFilter(sub))
	}
	return out
}

func ingressGatewayOrders(keys []*gen.IngressGatewayOrderBy) []query.Order[ingressgateway.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingressgateway.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[ingressgateway.OrderField]{Field: ingressgateway.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func ingressGatewayPage(res query.Result[ingressgateway.IngressGateway]) *gen.IngressGatewayPage {
	out := &gen.IngressGatewayPage{Items: make([]*gen.IngressGateway, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressGatewayNode(v))
	}
	return out
}
