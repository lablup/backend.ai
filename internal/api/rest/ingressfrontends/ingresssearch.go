package ingressfrontendsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/ingressfrontendapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressfrontends/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchIngresses reads one page of all ingresses.
func (h *Handler) AdminSearchIngresses(ctx context.Context, req gen.AdminSearchIngressesRequestObject) (gen.AdminSearchIngressesResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = adminIngressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.AdminSearchIngresses(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchIngresses200JSONResponse(ingressPage(res)), nil
}

// SearchIngressesOfProject reads one page of the ingresses of a project.
func (h *Handler) SearchIngressesOfProject(ctx context.Context, req gen.SearchIngressesOfProjectRequestObject) (gen.SearchIngressesOfProjectResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = ingressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchIngressesOfProject(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfProject200JSONResponse(ingressPage(res)), nil
}

// SearchIngressesOfDeployment reads one page of the ingresses of a deployment.
func (h *Handler) SearchIngressesOfDeployment(ctx context.Context, req gen.SearchIngressesOfDeploymentRequestObject) (gen.SearchIngressesOfDeploymentResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = ingressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchIngressesOfTarget(ctx, deploymentTarget(req.DeploymentId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfDeployment200JSONResponse(ingressPage(res)), nil
}

// SearchIngressesOfSession reads one page of the ingresses of a session.
func (h *Handler) SearchIngressesOfSession(ctx context.Context, req gen.SearchIngressesOfSessionRequestObject) (gen.SearchIngressesOfSessionResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = ingressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchIngressesOfTarget(ctx, sessionTarget(req.SessionId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfSession200JSONResponse(ingressPage(res)), nil
}

// SearchIngressesOfIngressGatewayGroup reads one page of the ingresses of an ingress gateway group.
func (h *Handler) SearchIngressesOfIngressGatewayGroup(ctx context.Context, req gen.SearchIngressesOfIngressGatewayGroupRequestObject) (gen.SearchIngressesOfIngressGatewayGroupResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = ingressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchIngressesOfGroup(ctx, entity.NewID[ingressgatewaygroup.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfIngressGatewayGroup200JSONResponse(ingressPage(res)), nil
}

// SearchIngressesOfIngressGateway reads one page of the ingresses that use an ingress gateway.
func (h *Handler) SearchIngressesOfIngressGateway(ctx context.Context, req gen.SearchIngressesOfIngressGatewayRequestObject) (gen.SearchIngressesOfIngressGatewayResponseObject, error) {
	var page pageBody
	var filter ingressfrontend.IngressFilter
	if b := req.Body; b != nil {
		page = pageBody{Limit: b.Limit, Offset: b.Offset, OrderBy: b.OrderBy}
		if b.Filter != nil {
			filter = ingressFilter(*b.Filter)
		}
	}
	in, err := ingressSearchInput(filter, page)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchIngressesOfGateway(ctx, entity.NewID[ingressgateway.Kind](req.IngressGatewayId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchIngressesOfIngressGateway200JSONResponse(ingressPage(res)), nil
}

// pageBody is the order and the page of an ingress search body.
type pageBody struct {
	Limit   *int
	Offset  *int
	OrderBy *[]gen.IngressOrderBy
}

func ingressSearchInput(filter ingressfrontend.IngressFilter, b pageBody) (ingressfrontend.IngressSearchInput, error) {
	in := ingressfrontend.IngressSearchInput{Filter: filter}
	p, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = p
	if b.OrderBy == nil {
		return in, nil
	}
	for _, k := range *b.OrderBy {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(ingressfrontendapi.InvalidFilter, *k.CreatedAt)
		if err != nil {
			return in, err
		}
		in.Order = append(in.Order, query.Order[ingressfrontend.IngressOrderField]{Field: ingressfrontend.IngressOrderCreatedAt, Direction: d})
	}
	return in, nil
}

func ingressFilter(f gen.IngressFilter) ingressfrontend.IngressFilter {
	return ingressfrontend.IngressFilter{
		TargetEntityType: restfilter.String((*restfilter.StringInput)(f.TargetEntityType)),
		AppName:          restfilter.String((*restfilter.StringInput)(f.AppName)),
		TargetPort:       restfilter.Int((*restfilter.IntInput)(f.TargetPort)),
		CreatedAt:        restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
}

func adminIngressFilter(f gen.AdminIngressFilter) ingressfrontend.IngressFilter {
	out := ingressFilter(gen.IngressFilter{TargetEntityType: f.TargetEntityType, AppName: f.AppName, TargetPort: f.TargetPort, CreatedAt: f.CreatedAt})
	for _, n := range []struct {
		in  *[]gen.AdminIngressFilter
		out *[]ingressfrontend.IngressFilter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if n.in == nil {
			continue
		}
		for _, sub := range *n.in {
			*n.out = append(*n.out, adminIngressFilter(sub))
		}
	}
	return out
}

func ingressPage(res query.Result[ingressfrontend.Ingress]) gen.IngressPage {
	out := gen.IngressPage{Items: make([]gen.Ingress, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, ingressResponse(v))
	}
	return out
}

func ingressResponse(v ingressfrontend.Ingress) gen.Ingress {
	out := gen.Ingress{
		Id: v.ID.UUID(), TargetEntityType: string(v.Target.Type), TargetEntityId: v.Target.UUID,
		AppName: v.AppName, TargetPort: v.TargetPort, Frontends: make([]gen.IngressFrontend, 0, len(v.Frontends)),
	}
	for _, f := range v.Frontends {
		out.Frontends = append(out.Frontends, response(f))
	}
	return out
}
