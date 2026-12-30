package ingressgatewaygroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/ingressgatewaygroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgatewaygroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchIngressGatewayGroups reads one page of all ingress gateway groups.
func (h *Handler) AdminSearchIngressGatewayGroups(ctx context.Context, req gen.AdminSearchIngressGatewayGroupsRequestObject) (gen.AdminSearchIngressGatewayGroupsResponseObject, error) {
	var in ingressgatewaygroup.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchIngressGatewayGroups200JSONResponse(page(res)), nil
}

// SearchUsableIngressGatewayGroupsOfProject reads one page of the ingress gateway groups the project may use.
func (h *Handler) SearchUsableIngressGatewayGroupsOfProject(ctx context.Context, req gen.SearchUsableIngressGatewayGroupsOfProjectRequestObject) (gen.SearchUsableIngressGatewayGroupsOfProjectResponseObject, error) {
	var in ingressgatewaygroup.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchUsable(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	return gen.SearchUsableIngressGatewayGroupsOfProject200JSONResponse(page(res)), nil
}

// SearchAllowedIngressGatewayGroupsOfDomain reads one page of the ingress gateway groups linked to the domain.
func (h *Handler) SearchAllowedIngressGatewayGroupsOfDomain(ctx context.Context, req gen.SearchAllowedIngressGatewayGroupsOfDomainRequestObject) (gen.SearchAllowedIngressGatewayGroupsOfDomainResponseObject, error) {
	res, err := h.searchAllowed(ctx, ingressgatewaygroup.DomainScope(entity.NewID[entity.DomainKind](req.DomainId)), req.Body)
	if err != nil {
		return nil, err
	}
	return gen.SearchAllowedIngressGatewayGroupsOfDomain200JSONResponse(page(res)), nil
}

// SearchAllowedIngressGatewayGroupsOfProject reads one page of the ingress gateway groups linked to the project.
func (h *Handler) SearchAllowedIngressGatewayGroupsOfProject(ctx context.Context, req gen.SearchAllowedIngressGatewayGroupsOfProjectRequestObject) (gen.SearchAllowedIngressGatewayGroupsOfProjectResponseObject, error) {
	res, err := h.searchAllowed(ctx, ingressgatewaygroup.ProjectScope(entity.NewID[entity.ProjectKind](req.ProjectId)), req.Body)
	if err != nil {
		return nil, err
	}
	return gen.SearchAllowedIngressGatewayGroupsOfProject200JSONResponse(page(res)), nil
}

func (h *Handler) searchAllowed(ctx context.Context, scope ingressgatewaygroup.Scope, b *gen.SearchAllowedIngressGatewayGroupsInput) (query.Result[ingressgatewaygroup.IngressGatewayGroup], error) {
	var in ingressgatewaygroup.SearchInput
	if b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return query.Result[ingressgatewaygroup.IngressGatewayGroup]{}, err
		}
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return query.Result[ingressgatewaygroup.IngressGatewayGroup]{}, err
			}
		}
	}
	return h.ops.SearchAllowed(ctx, scope, in)
}

// SearchDomainsOfIngressGatewayGroup reads one page of the domains allowed to use the ingress gateway group.
func (h *Handler) SearchDomainsOfIngressGatewayGroup(ctx context.Context, req gen.SearchDomainsOfIngressGatewayGroupRequestObject) (gen.SearchDomainsOfIngressGatewayGroupResponseObject, error) {
	var in ingressgatewaygroup.RelationSearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if f := b.Filter; f != nil {
			in.Filter = relationFilter((*restfilter.UUIDInput)(f.DomainId), (*restfilter.UUIDInput)(f.IngressGatewayGroupId))
		}
	}
	res, err := h.ops.SearchDomains(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.DomainIngressGatewayGroupPage{Items: make([]gen.DomainIngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.DomainIngressGatewayGroup{DomainId: v.HolderID.UUID(), IngressGatewayGroupId: v.IngressGatewayGroupID.UUID()})
	}
	return gen.SearchDomainsOfIngressGatewayGroup200JSONResponse(out), nil
}

// SearchProjectsOfIngressGatewayGroup reads one page of the projects allowed to use the ingress gateway group.
func (h *Handler) SearchProjectsOfIngressGatewayGroup(ctx context.Context, req gen.SearchProjectsOfIngressGatewayGroupRequestObject) (gen.SearchProjectsOfIngressGatewayGroupResponseObject, error) {
	var in ingressgatewaygroup.RelationSearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if f := b.Filter; f != nil {
			in.Filter = relationFilter((*restfilter.UUIDInput)(f.ProjectId), (*restfilter.UUIDInput)(f.IngressGatewayGroupId))
		}
	}
	res, err := h.ops.SearchProjects(ctx, entity.NewID[ingressgatewaygroupid.Kind](req.IngressGatewayGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectIngressGatewayGroupPage{Items: make([]gen.ProjectIngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.ProjectIngressGatewayGroup{ProjectId: v.HolderID.UUID(), IngressGatewayGroupId: v.IngressGatewayGroupID.UUID()})
	}
	return gen.SearchProjectsOfIngressGatewayGroup200JSONResponse(out), nil
}

func relationFilter(holder, group *restfilter.UUIDInput) ingressgatewaygroup.RelationFilter {
	return ingressgatewaygroup.RelationFilter{HolderID: restfilter.UUID(holder), IngressGatewayGroupID: restfilter.UUID(group)}
}

// searchInput is the page and the order of a search; the caller sets the filter.
func searchInput(args pageinput.Args, orderBy *[]gen.IngressGatewayGroupOrderBy) (ingressgatewaygroup.SearchInput, error) {
	var in ingressgatewaygroup.SearchInput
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

func filter(f gen.IngressGatewayGroupFilter) (ingressgatewaygroup.Filter, error) {
	out := ingressgatewaygroup.Filter{
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		IsDefault: f.IsDefault,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	if f.Purpose != nil {
		out.Purpose, err = restfilter.EnumFilter[gen.IngressGatewayGroupPurpose, ingressgatewaygroup.Purpose](ingressgatewaygroupapi.InvalidFilter, (*restfilter.EnumInput[gen.IngressGatewayGroupPurpose])(f.Purpose))
	}
	return out, err
}

func adminFilter(f gen.AdminIngressGatewayGroupFilter) (ingressgatewaygroup.Filter, error) {
	out, err := filter(gen.IngressGatewayGroupFilter{Name: f.Name, Purpose: f.Purpose, IsDefault: f.IsDefault, CreatedAt: f.CreatedAt})
	if err != nil {
		return out, err
	}
	for _, n := range []struct {
		in  *[]gen.AdminIngressGatewayGroupFilter
		out *[]ingressgatewaygroup.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if n.in == nil {
			continue
		}
		for _, sub := range *n.in {
			v, err := adminFilter(sub)
			if err != nil {
				return out, err
			}
			*n.out = append(*n.out, v)
		}
	}
	return out, nil
}

func orders(keys []gen.IngressGatewayGroupOrderBy) ([]query.Order[ingressgatewaygroup.OrderField], error) {
	out := make([]query.Order[ingressgatewaygroup.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressgatewaygroup.OrderField
			dir   *gen.OrderDirection
		}{{ingressgatewaygroup.OrderName, k.Name}, {ingressgatewaygroup.OrderCreatedAt, k.CreatedAt}} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(ingressgatewaygroupapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[ingressgatewaygroup.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

func page(res query.Result[ingressgatewaygroup.IngressGatewayGroup]) gen.IngressGatewayGroupPage {
	out := gen.IngressGatewayGroupPage{Items: make([]gen.IngressGatewayGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}
