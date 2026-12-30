package ingressgroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/ingressgroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/ingressgroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// AdminSearchIngressGroups reads one page of all ingress groups.
func (h *Handler) AdminSearchIngressGroups(ctx context.Context, req gen.AdminSearchIngressGroupsRequestObject) (gen.AdminSearchIngressGroupsResponseObject, error) {
	var in ingressgroup.SearchInput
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
	return gen.AdminSearchIngressGroups200JSONResponse(page(res)), nil
}

// SearchUsableIngressGroupsOfProject reads one page of the ingress groups the project may use.
func (h *Handler) SearchUsableIngressGroupsOfProject(ctx context.Context, req gen.SearchUsableIngressGroupsOfProjectRequestObject) (gen.SearchUsableIngressGroupsOfProjectResponseObject, error) {
	var in ingressgroup.SearchInput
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
	return gen.SearchUsableIngressGroupsOfProject200JSONResponse(page(res)), nil
}

// SearchAllowedIngressGroupsOfDomain reads one page of the ingress groups linked to the domain.
func (h *Handler) SearchAllowedIngressGroupsOfDomain(ctx context.Context, req gen.SearchAllowedIngressGroupsOfDomainRequestObject) (gen.SearchAllowedIngressGroupsOfDomainResponseObject, error) {
	res, err := h.searchAllowed(ctx, ingressgroup.DomainScope(entity.NewID[entity.DomainKind](req.DomainId)), req.Body)
	if err != nil {
		return nil, err
	}
	return gen.SearchAllowedIngressGroupsOfDomain200JSONResponse(page(res)), nil
}

// SearchAllowedIngressGroupsOfProject reads one page of the ingress groups linked to the project.
func (h *Handler) SearchAllowedIngressGroupsOfProject(ctx context.Context, req gen.SearchAllowedIngressGroupsOfProjectRequestObject) (gen.SearchAllowedIngressGroupsOfProjectResponseObject, error) {
	res, err := h.searchAllowed(ctx, ingressgroup.ProjectScope(entity.NewID[entity.ProjectKind](req.ProjectId)), req.Body)
	if err != nil {
		return nil, err
	}
	return gen.SearchAllowedIngressGroupsOfProject200JSONResponse(page(res)), nil
}

func (h *Handler) searchAllowed(ctx context.Context, scope ingressgroup.Scope, b *gen.SearchAllowedIngressGroupsInput) (query.Result[ingressgroup.IngressGroup], error) {
	var in ingressgroup.SearchInput
	if b != nil {
		var err error
		if in, err = searchInput(pageinput.Args{Limit: b.Limit, Offset: b.Offset}, b.OrderBy); err != nil {
			return query.Result[ingressgroup.IngressGroup]{}, err
		}
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
				return query.Result[ingressgroup.IngressGroup]{}, err
			}
		}
	}
	return h.ops.SearchAllowed(ctx, scope, in)
}

// SearchDomainsOfIngressGroup reads one page of the domains allowed to use the ingress group.
func (h *Handler) SearchDomainsOfIngressGroup(ctx context.Context, req gen.SearchDomainsOfIngressGroupRequestObject) (gen.SearchDomainsOfIngressGroupResponseObject, error) {
	var in ingressgroup.RelationSearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if f := b.Filter; f != nil {
			in.Filter = relationFilter((*restfilter.UUIDInput)(f.DomainId), (*restfilter.UUIDInput)(f.IngressGroupId))
		}
	}
	res, err := h.ops.SearchDomains(ctx, entity.NewID[ingressgroupid.Kind](req.IngressGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.DomainIngressGroupPage{Items: make([]gen.DomainIngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.DomainIngressGroup{DomainId: v.HolderID.UUID(), IngressGroupId: v.IngressGroupID.UUID()})
	}
	return gen.SearchDomainsOfIngressGroup200JSONResponse(out), nil
}

// SearchProjectsOfIngressGroup reads one page of the projects allowed to use the ingress group.
func (h *Handler) SearchProjectsOfIngressGroup(ctx context.Context, req gen.SearchProjectsOfIngressGroupRequestObject) (gen.SearchProjectsOfIngressGroupResponseObject, error) {
	var in ingressgroup.RelationSearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if f := b.Filter; f != nil {
			in.Filter = relationFilter((*restfilter.UUIDInput)(f.ProjectId), (*restfilter.UUIDInput)(f.IngressGroupId))
		}
	}
	res, err := h.ops.SearchProjects(ctx, entity.NewID[ingressgroupid.Kind](req.IngressGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.ProjectIngressGroupPage{Items: make([]gen.ProjectIngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.ProjectIngressGroup{ProjectId: v.HolderID.UUID(), IngressGroupId: v.IngressGroupID.UUID()})
	}
	return gen.SearchProjectsOfIngressGroup200JSONResponse(out), nil
}

func relationFilter(holder, group *restfilter.UUIDInput) ingressgroup.RelationFilter {
	return ingressgroup.RelationFilter{HolderID: restfilter.UUID(holder), IngressGroupID: restfilter.UUID(group)}
}

// searchInput is the page and the order of a search; the caller sets the filter.
func searchInput(args pageinput.Args, orderBy *[]gen.IngressGroupOrderBy) (ingressgroup.SearchInput, error) {
	var in ingressgroup.SearchInput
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

func filter(f gen.IngressGroupFilter) (ingressgroup.Filter, error) {
	out := ingressgroup.Filter{
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)),
		IsDefault: f.IsDefault,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}
	var err error
	if f.Purpose != nil {
		out.Purpose, err = restfilter.EnumFilter[gen.IngressGroupPurpose, ingressgroup.Purpose](ingressgroupapi.InvalidFilter, (*restfilter.EnumInput[gen.IngressGroupPurpose])(f.Purpose))
	}
	return out, err
}

func adminFilter(f gen.AdminIngressGroupFilter) (ingressgroup.Filter, error) {
	out, err := filter(gen.IngressGroupFilter{Name: f.Name, Purpose: f.Purpose, IsDefault: f.IsDefault, CreatedAt: f.CreatedAt})
	if err != nil {
		return out, err
	}
	for _, n := range []struct {
		in  *[]gen.AdminIngressGroupFilter
		out *[]ingressgroup.Filter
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

func orders(keys []gen.IngressGroupOrderBy) ([]query.Order[ingressgroup.OrderField], error) {
	out := make([]query.Order[ingressgroup.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field ingressgroup.OrderField
			dir   *gen.OrderDirection
		}{{ingressgroup.OrderName, k.Name}, {ingressgroup.OrderCreatedAt, k.CreatedAt}} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(ingressgroupapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[ingressgroup.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}

func page(res query.Result[ingressgroup.IngressGroup]) gen.IngressGroupPage {
	out := gen.IngressGroupPage{Items: make([]gen.IngressGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}
