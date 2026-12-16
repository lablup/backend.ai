package resourcegroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourcegroupapi"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// ScopedSearchResourceGroups reads one page of the resource groups related to the domains,
// projects and users of the scope.
func (h *Handler) ScopedSearchResourceGroups(ctx context.Context, req gen.ScopedSearchResourceGroupsRequestObject) (gen.ScopedSearchResourceGroupsResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := resourcegroup.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	found, err := h.ops.ScopedSearch(ctx, scopes(b.Scope), in)
	if err != nil {
		return nil, err
	}
	items, err := h.responses(ctx, found.Items, false)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchResourceGroups200JSONResponse(gen.ResourceGroupPage{Items: items, TotalCount: found.Total}), nil
}

// scopes lists the scopes of a request: the domains, then the projects, then the users.
func scopes(s gen.ResourceGroupScope) []resourcegroup.Scope {
	var out []resourcegroup.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out = append(out, resourcegroup.DomainScope(entity.NewID[entity.DomainKind](id)))
		}
	}
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out = append(out, resourcegroup.ProjectScope(entity.NewID[entity.ProjectKind](id)))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out = append(out, resourcegroup.UserScope(entity.NewID[entity.UserKind](id)))
		}
	}
	return out
}

func scopedFilter(f gen.ScopedResourceGroupFilter) (resourcegroup.Filter, error) {
	if f.Domains != nil || f.Projects != nil || f.Users != nil || f.Sessions != nil || f.Deployments != nil {
		return resourcegroup.Filter{}, resourcegroupapi.InvalidFilter(resourcegroupapi.UnsupportedRelationFilter)
	}
	out := resourcegroup.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsActive: f.IsActive, IsPublic: f.IsPublic, IsDefault: f.IsDefault,
		SchedulingProfileID: restfilter.UUID((*restfilter.UUIDInput)(f.SchedulingProfileId)), SessionProfileID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)), Description: restfilter.String((*restfilter.StringInput)(f.Description)),
		Labels: labels(f.Labels),
	}
	var err error
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nestedScoped(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedResourceGroupFilter) ([]resourcegroup.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]resourcegroup.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}
