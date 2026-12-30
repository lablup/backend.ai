package ingressgatewaysrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/ingressgatewayapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgateways/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchIngressGateways reads one page of all ingress gateways.
func (h *Handler) AdminSearchIngressGateways(ctx context.Context, req gen.AdminSearchIngressGatewaysRequestObject) (gen.AdminSearchIngressGatewaysResponseObject, error) {
	var in ingressgateway.SearchInput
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
	return gen.AdminSearchIngressGateways200JSONResponse(page(res)), nil
}

// SearchIngressGatewaysOfIngressGatewayGroup reads one page of the ingress gateways of an ingress gateway group.
func (h *Handler) SearchIngressGatewaysOfIngressGatewayGroup(ctx context.Context, req gen.SearchIngressGatewaysOfIngressGatewayGroupRequestObject) (gen.SearchIngressGatewaysOfIngressGatewayGroupResponseObject, error) {
	var in ingressgateway.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = filter(*b.Filter)
		}
	}
	res, err := h.ops.ListUnderGroup(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressGatewaysOfIngressGatewayGroup200JSONResponse(page(res)), nil
}

// SearchIngressGatewaysOfExecutionEnvironment reads one page of the ingress gateways of an execution
// environment.
func (h *Handler) SearchIngressGatewaysOfExecutionEnvironment(ctx context.Context, req gen.SearchIngressGatewaysOfExecutionEnvironmentRequestObject) (gen.SearchIngressGatewaysOfExecutionEnvironmentResponseObject, error) {
	var in ingressgateway.SearchInput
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
	return gen.SearchIngressGatewaysOfExecutionEnvironment200JSONResponse(page(res)), nil
}

// SearchAllowedIngressGatewaysOfDomain reads one page of the ingress gateways of the groups linked
// to a domain.
func (h *Handler) SearchAllowedIngressGatewaysOfDomain(ctx context.Context, req gen.SearchAllowedIngressGatewaysOfDomainRequestObject) (gen.SearchAllowedIngressGatewaysOfDomainResponseObject, error) {
	var in ingressgateway.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = filter(*b.Filter)
		}
	}
	res, err := h.ops.ListUnderDomain(ctx, entity.NewID[entity.DomainKind](req.DomainId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchAllowedIngressGatewaysOfDomain200JSONResponse(page(res)), nil
}

// SearchUsableIngressGatewaysOfProject reads one page of the ingress gateways a project may use.
func (h *Handler) SearchUsableIngressGatewaysOfProject(ctx context.Context, req gen.SearchUsableIngressGatewaysOfProjectRequestObject) (gen.SearchUsableIngressGatewaysOfProjectResponseObject, error) {
	var in ingressgateway.SearchInput
	var resourceGroup *entity.ResourceGroupID
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = filter(*b.Filter)
		}
		if b.ResourceGroupId != nil {
			resourceGroup = new(entity.NewID[entity.ResourceGroupKind](*b.ResourceGroupId))
		}
	}
	res, err := h.ops.ListUnderProject(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), resourceGroup, in)
	if err != nil {
		return nil, err
	}
	return gen.SearchUsableIngressGatewaysOfProject200JSONResponse(page(res)), nil
}

// searchInput is the page and the order of a search; the caller sets the filter.
func searchInput(args pageinput.Args, orderBy *[]gen.IngressGatewayOrderBy) (ingressgateway.SearchInput, error) {
	var in ingressgateway.SearchInput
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

func filter(f gen.IngressGatewayFilter) ingressgateway.Filter {
	return ingressgateway.Filter{
		IngressGatewayGroupID:  restfilter.UUID((*restfilter.UUIDInput)(f.IngressGatewayGroupId)),
		ExecutionEnvironmentID: restfilter.UUID((*restfilter.UUIDInput)(f.ExecutionEnvironmentId)),
		GatewayName:            restfilter.String((*restfilter.StringInput)(f.GatewayName)),
		CreatedAt:              restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminFilter(f gen.AdminIngressGatewayFilter) ingressgateway.Filter {
	out := filter(gen.IngressGatewayFilter{
		IngressGatewayGroupId: f.IngressGatewayGroupId, ExecutionEnvironmentId: f.ExecutionEnvironmentId,
		GatewayName: f.GatewayName, CreatedAt: f.CreatedAt,
	})
	for _, n := range []struct {
		in  *[]gen.AdminIngressGatewayFilter
		out *[]ingressgateway.Filter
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

func orders(keys []gen.IngressGatewayOrderBy) ([]query.Order[ingressgateway.OrderField], error) {
	out := make([]query.Order[ingressgateway.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(ingressgatewayapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[ingressgateway.OrderField]{Field: ingressgateway.OrderCreatedAt, Direction: d})
	}
	return out, nil
}

func page(res query.Result[ingressgateway.IngressGateway]) gen.IngressGatewayPage {
	out := gen.IngressGatewayPage{Items: make([]gen.IngressGateway, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}
