package resourcegroupsrest

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// LinkResourceGroupStorageVolume relates one resource group and one storage volume.
func (h *Handler) LinkResourceGroupStorageVolume(ctx context.Context, req gen.LinkResourceGroupStorageVolumeRequestObject) (gen.LinkResourceGroupStorageVolumeResponseObject, error) {
	r, err := h.volumes.Link(ctx, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: volumePair(req.Body.ResourceGroupId, req.Body.StorageVolumeId)})
	if err != nil {
		return nil, err
	}
	return gen.LinkResourceGroupStorageVolume200JSONResponse(volumeResponse(r)), nil
}

// UnlinkResourceGroupStorageVolume unrelates one resource group and one storage volume.
func (h *Handler) UnlinkResourceGroupStorageVolume(ctx context.Context, req gen.UnlinkResourceGroupStorageVolumeRequestObject) (gen.UnlinkResourceGroupStorageVolumeResponseObject, error) {
	r, err := h.volumes.Unlink(ctx, volumePair(req.Body.ResourceGroupId, req.Body.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkResourceGroupStorageVolume200JSONResponse{ResourceGroupId: r.ResourceGroupID.UUID(), StorageVolumeId: r.StorageVolumeID.UUID()}, nil
}

// UpdateResourceGroupStorageVolume changes the default mark of a relation.
func (h *Handler) UpdateResourceGroupStorageVolume(ctx context.Context, req gen.UpdateResourceGroupStorageVolumeRequestObject) (gen.UpdateResourceGroupStorageVolumeResponseObject, error) {
	b := req.Body
	r, err := h.volumes.Update(ctx, resourcegroup.StorageVolumeUpdateInput{
		StorageVolumePair: volumePair(b.ResourceGroupId, b.StorageVolumeId), IsDefault: b.IsDefault,
	})
	if err != nil {
		return nil, err
	}
	return gen.UpdateResourceGroupStorageVolume200JSONResponse(volumeResponse(r)), nil
}

// EnableResourceGroupStorageVolume lets the resource group use the storage volume.
func (h *Handler) EnableResourceGroupStorageVolume(ctx context.Context, req gen.EnableResourceGroupStorageVolumeRequestObject) (gen.EnableResourceGroupStorageVolumeResponseObject, error) {
	r, err := h.volumes.Enable(ctx, volumePair(req.Body.ResourceGroupId, req.Body.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.EnableResourceGroupStorageVolume200JSONResponse(volumeResponse(r)), nil
}

// DisableResourceGroupStorageVolume stops the resource group from using the storage volume.
func (h *Handler) DisableResourceGroupStorageVolume(ctx context.Context, req gen.DisableResourceGroupStorageVolumeRequestObject) (gen.DisableResourceGroupStorageVolumeResponseObject, error) {
	r, err := h.volumes.Disable(ctx, volumePair(req.Body.ResourceGroupId, req.Body.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.DisableResourceGroupStorageVolume200JSONResponse(volumeResponse(r)), nil
}

// AdminSearchResourceGroupStorageVolumes reads one page of the relations of every resource group.
func (h *Handler) AdminSearchResourceGroupStorageVolumes(ctx context.Context, req gen.AdminSearchResourceGroupStorageVolumesRequestObject) (gen.AdminSearchResourceGroupStorageVolumesResponseObject, error) {
	var in resourcegroup.StorageVolumeSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			in.Filter = adminVolumeFilter(*b.Filter)
		}
	}
	res, err := h.volumes.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ResourceGroupStorageVolumePage{Items: make([]gen.ResourceGroupStorageVolume, 0, len(res.Items)), TotalCount: res.Total}
	for _, r := range res.Items {
		out.Items = append(out.Items, volumeResponse(r))
	}
	return gen.AdminSearchResourceGroupStorageVolumes200JSONResponse(out), nil
}

func volumePair(group, volume uuid.UUID) resourcegroup.StorageVolumePair {
	return resourcegroup.StorageVolumePair{
		ResourceGroupID: groupID(group),
		StorageVolumeID: entity.NewID[entity.StorageVolumeKind](volume),
	}
}

func volumeResponse(r resourcegroup.StorageVolumeRelation) gen.ResourceGroupStorageVolume {
	return gen.ResourceGroupStorageVolume{
		ResourceGroupId: r.ResourceGroupID.UUID(), StorageVolumeId: r.StorageVolumeID.UUID(), Enabled: r.Enabled, IsDefault: r.IsDefault,
	}
}

func adminVolumeFilter(f gen.AdminResourceGroupStorageVolumeFilter) resourcegroup.StorageVolumeFilter {
	out := resourcegroup.StorageVolumeFilter{
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		StorageVolumeID: restfilter.UUID((*restfilter.UUIDInput)(f.StorageVolumeId)),
		Enabled:         f.Enabled,
		IsDefault:       f.IsDefault,
	}
	out.And, out.Or, out.Not = nestedVolumeFilters(f.AND), nestedVolumeFilters(f.OR), nestedVolumeFilters(f.NOT)
	return out
}

// nestedVolumeFilters converts the list of a nested filter; a nil list is nil.
func nestedVolumeFilters(list *[]gen.AdminResourceGroupStorageVolumeFilter) []resourcegroup.StorageVolumeFilter {
	if list == nil {
		return nil
	}
	out := make([]resourcegroup.StorageVolumeFilter, len(*list))
	for i, f := range *list {
		out[i] = adminVolumeFilter(f)
	}
	return out
}
