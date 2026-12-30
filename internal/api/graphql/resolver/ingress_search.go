package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ingressSearch is the page and the order of a search; the caller sets the filter.
func ingressSearch(ctx context.Context, orderBy []*gen.IngressOrderBy, args pageinput.Args) (ingress.SearchInput, error) {
	var in ingress.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page, in.Skip, in.Order = p, pageSkip(ctx), ingressOrders(orderBy)
	return in, nil
}

func ingressFilter(f *gen.IngressFilter) ingress.Filter {
	if f == nil {
		return ingress.Filter{}
	}
	return ingress.Filter{
		IngressGroupID:         uuidFilter(f.IngressGroupID),
		ExecutionEnvironmentID: uuidFilter(f.ExecutionEnvironmentID),
		GatewayName:            stringFilter(f.GatewayName),
		CreatedAt:              timeFilter(f.CreatedAt),
	}
}

func adminIngressFilter(f *gen.AdminIngressFilter) ingress.Filter {
	if f == nil {
		return ingress.Filter{}
	}
	out := ingressFilter(&gen.IngressFilter{
		IngressGroupID: f.IngressGroupID, ExecutionEnvironmentID: f.ExecutionEnvironmentID,
		GatewayName: f.GatewayName, CreatedAt: f.CreatedAt,
	})
	for _, sub := range f.And {
		out.And = append(out.And, adminIngressFilter(sub))
	}
	for _, sub := range f.Or {
		out.Or = append(out.Or, adminIngressFilter(sub))
	}
	for _, sub := range f.Not {
		out.Not = append(out.Not, adminIngressFilter(sub))
	}
	return out
}

func ingressOrders(keys []*gen.IngressOrderBy) []query.Order[ingress.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[ingress.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt != nil {
			out = append(out, query.Order[ingress.OrderField]{Field: ingress.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		}
	}
	return out
}

func ingressPage(res query.Result[ingress.Ingress]) *gen.IngressPage {
	out := &gen.IngressPage{Items: make([]*gen.Ingress, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressNode(v))
	}
	return out
}
