package ingressesrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/ingressapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingresses/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchIngresses reads one page of all ingresses.
func (h *Handler) AdminSearchIngresses(ctx context.Context, req gen.AdminSearchIngressesRequestObject) (gen.AdminSearchIngressesResponseObject, error) {
	var in ingress.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchIngresses200JSONResponse(page(res)), nil
}

// SearchIngressesOfIngressGroup reads one page of the ingresses of an ingress group.
func (h *Handler) SearchIngressesOfIngressGroup(ctx context.Context, req gen.SearchIngressesOfIngressGroupRequestObject) (gen.SearchIngressesOfIngressGroupResponseObject, error) {
	var in ingress.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = filter(*b.Filter)
		}
	}
	res, err := h.ops.SearchOfGroup(ctx, entity.NewID[ingressgroupid.Kind](req.IngressGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfIngressGroup200JSONResponse(page(res)), nil
}

// SearchIngressesOfExecutionEnvironment reads one page of the ingresses of an execution
// environment.
func (h *Handler) SearchIngressesOfExecutionEnvironment(ctx context.Context, req gen.SearchIngressesOfExecutionEnvironmentRequestObject) (gen.SearchIngressesOfExecutionEnvironmentResponseObject, error) {
	var in ingress.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = filter(*b.Filter)
		}
	}
	res, err := h.ops.SearchOfExecutionEnvironment(ctx, entity.NewID[entity.ExecutionEnvironmentKind](req.ExecutionEnvironmentId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfExecutionEnvironment200JSONResponse(page(res)), nil
}

// searchInput is the page and the order of a search; the caller sets the filter.
func searchInput(args pageinput.Args, orderBy *[]gen.IngressOrderBy) (ingress.SearchInput, error) {
	var in ingress.SearchInput
	p, err := args.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if orderBy != nil {
		in.Order, err = orders(*orderBy)
	}
	return in, err
}

func filter(f gen.IngressFilter) ingress.Filter {
	return ingress.Filter{
		IngressGroupID:         restfilter.UUID((*restfilter.UUIDInput)(f.IngressGroupId)),
		ExecutionEnvironmentID: restfilter.UUID((*restfilter.UUIDInput)(f.ExecutionEnvironmentId)),
		GatewayName:            restfilter.String((*restfilter.StringInput)(f.GatewayName)),
		CreatedAt:              restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminIngressFilter) ingress.Filter {
	out := filter(gen.IngressFilter{
		IngressGroupId: f.IngressGroupId, ExecutionEnvironmentId: f.ExecutionEnvironmentId,
		GatewayName: f.GatewayName, CreatedAt: f.CreatedAt,
	})
	for _, n := range []struct {
		in  *[]gen.AdminIngressFilter
		out *[]ingress.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if n.in == nil {
			continue
		}
		for _, sub := range *n.in {
			*n.out = append(*n.out, adminFilter(sub))
		}
	}
	return out
}

func orders(keys []gen.IngressOrderBy) ([]query.Order[ingress.OrderField], error) {
	out := make([]query.Order[ingress.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(ingressapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[ingress.OrderField]{Field: ingress.OrderCreatedAt, Direction: d})
	}
	return out, nil
}

func page(res query.Result[ingress.Ingress]) gen.IngressPage {
	out := gen.IngressPage{Items: make([]gen.Ingress, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}
