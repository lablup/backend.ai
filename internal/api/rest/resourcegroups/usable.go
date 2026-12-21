package resourcegroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// SearchUsableResourceGroupsOfProject reads one page of the resource groups a session of the
// project may be created in.
func (h *Handler) SearchUsableResourceGroupsOfProject(ctx context.Context, req gen.SearchUsableResourceGroupsOfProjectRequestObject) (gen.SearchUsableResourceGroupsOfProjectResponseObject, error) {
	var in resourcegroup.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in.Page, err = (pageinput.Args{Limit: b.Limit, Offset: b.Offset}).Page(); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = plainFilter(*b.Filter)
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	found, err := h.ops.SearchUsable(ctx, entity.NewID[entity.ProjectKind](req.ProjectId), in)
	if err != nil {
		return nil, err
	}
	items, err := h.responses(ctx, found.Items, false)
	if err != nil {
		return nil, err
	}
	return gen.SearchUsableResourceGroupsOfProject200JSONResponse(gen.ResourceGroupPage{Items: items, TotalCount: found.Total}), nil
}

// plainFilter converts the filter on the fields of a resource group: no relation and no nesting.
func plainFilter(f gen.ResourceGroupFilter) resourcegroup.Filter {
	return resourcegroup.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), IsActive: f.IsActive, IsPublic: f.IsPublic, IsDefault: f.IsDefault,
		SchedulingProfileID: restfilter.UUID((*restfilter.UUIDInput)(f.SchedulingProfileId)), SessionProfileID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionProfileId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		Name:      restfilter.String((*restfilter.StringInput)(f.Name)), Description: restfilter.String((*restfilter.StringInput)(f.Description)),
	}
}
