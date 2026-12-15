package resourcegroupsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/rest/resourcegroups/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// The operations of the relations of a resource group (the domain, project, user and storage volume
// relations) and the scoped search are not implemented yet: each answers 501.

// LinkDomainResourceGroup is not implemented.
func (h *Handler) LinkDomainResourceGroup(_ context.Context, _ gen.LinkDomainResourceGroupRequestObject) (gen.LinkDomainResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Create, "LinkDomainResourceGroup")
}

// PartialBulkLinkDomainResourceGroup is not implemented.
func (h *Handler) PartialBulkLinkDomainResourceGroup(_ context.Context, _ gen.PartialBulkLinkDomainResourceGroupRequestObject) (gen.PartialBulkLinkDomainResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkLinkDomainResourceGroup")
}

// PartialBulkUnlinkDomainResourceGroup is not implemented.
func (h *Handler) PartialBulkUnlinkDomainResourceGroup(_ context.Context, _ gen.PartialBulkUnlinkDomainResourceGroupRequestObject) (gen.PartialBulkUnlinkDomainResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkUnlinkDomainResourceGroup")
}

// AdminSearchDomainResourceGroups is not implemented.
func (h *Handler) AdminSearchDomainResourceGroups(_ context.Context, _ gen.AdminSearchDomainResourceGroupsRequestObject) (gen.AdminSearchDomainResourceGroupsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchDomainResourceGroups")
}

// UnlinkDomainResourceGroup is not implemented.
func (h *Handler) UnlinkDomainResourceGroup(_ context.Context, _ gen.UnlinkDomainResourceGroupRequestObject) (gen.UnlinkDomainResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UnlinkDomainResourceGroup")
}

// LinkProjectResourceGroup is not implemented.
func (h *Handler) LinkProjectResourceGroup(_ context.Context, _ gen.LinkProjectResourceGroupRequestObject) (gen.LinkProjectResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Create, "LinkProjectResourceGroup")
}

// PartialBulkLinkProjectResourceGroup is not implemented.
func (h *Handler) PartialBulkLinkProjectResourceGroup(_ context.Context, _ gen.PartialBulkLinkProjectResourceGroupRequestObject) (gen.PartialBulkLinkProjectResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkLinkProjectResourceGroup")
}

// PartialBulkUnlinkProjectResourceGroup is not implemented.
func (h *Handler) PartialBulkUnlinkProjectResourceGroup(_ context.Context, _ gen.PartialBulkUnlinkProjectResourceGroupRequestObject) (gen.PartialBulkUnlinkProjectResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkUnlinkProjectResourceGroup")
}

// AdminSearchProjectResourceGroups is not implemented.
func (h *Handler) AdminSearchProjectResourceGroups(_ context.Context, _ gen.AdminSearchProjectResourceGroupsRequestObject) (gen.AdminSearchProjectResourceGroupsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchProjectResourceGroups")
}

// UnlinkProjectResourceGroup is not implemented.
func (h *Handler) UnlinkProjectResourceGroup(_ context.Context, _ gen.UnlinkProjectResourceGroupRequestObject) (gen.UnlinkProjectResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UnlinkProjectResourceGroup")
}

// DisableResourceGroupStorageVolume is not implemented.
func (h *Handler) DisableResourceGroupStorageVolume(_ context.Context, _ gen.DisableResourceGroupStorageVolumeRequestObject) (gen.DisableResourceGroupStorageVolumeResponseObject, error) {
	return nil, notImplemented(errcode.Update, "DisableResourceGroupStorageVolume")
}

// EnableResourceGroupStorageVolume is not implemented.
func (h *Handler) EnableResourceGroupStorageVolume(_ context.Context, _ gen.EnableResourceGroupStorageVolumeRequestObject) (gen.EnableResourceGroupStorageVolumeResponseObject, error) {
	return nil, notImplemented(errcode.Update, "EnableResourceGroupStorageVolume")
}

// LinkResourceGroupStorageVolume is not implemented.
func (h *Handler) LinkResourceGroupStorageVolume(_ context.Context, _ gen.LinkResourceGroupStorageVolumeRequestObject) (gen.LinkResourceGroupStorageVolumeResponseObject, error) {
	return nil, notImplemented(errcode.Create, "LinkResourceGroupStorageVolume")
}

// AdminSearchResourceGroupStorageVolumes is not implemented.
func (h *Handler) AdminSearchResourceGroupStorageVolumes(_ context.Context, _ gen.AdminSearchResourceGroupStorageVolumesRequestObject) (gen.AdminSearchResourceGroupStorageVolumesResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchResourceGroupStorageVolumes")
}

// UnlinkResourceGroupStorageVolume is not implemented.
func (h *Handler) UnlinkResourceGroupStorageVolume(_ context.Context, _ gen.UnlinkResourceGroupStorageVolumeRequestObject) (gen.UnlinkResourceGroupStorageVolumeResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UnlinkResourceGroupStorageVolume")
}

// UpdateResourceGroupStorageVolume is not implemented.
func (h *Handler) UpdateResourceGroupStorageVolume(_ context.Context, _ gen.UpdateResourceGroupStorageVolumeRequestObject) (gen.UpdateResourceGroupStorageVolumeResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UpdateResourceGroupStorageVolume")
}

// ScopedSearchResourceGroups is not implemented.
func (h *Handler) ScopedSearchResourceGroups(_ context.Context, _ gen.ScopedSearchResourceGroupsRequestObject) (gen.ScopedSearchResourceGroupsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "ScopedSearchResourceGroups")
}

// LinkUserResourceGroup is not implemented.
func (h *Handler) LinkUserResourceGroup(_ context.Context, _ gen.LinkUserResourceGroupRequestObject) (gen.LinkUserResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Create, "LinkUserResourceGroup")
}

// PartialBulkLinkUserResourceGroup is not implemented.
func (h *Handler) PartialBulkLinkUserResourceGroup(_ context.Context, _ gen.PartialBulkLinkUserResourceGroupRequestObject) (gen.PartialBulkLinkUserResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkLinkUserResourceGroup")
}

// PartialBulkUnlinkUserResourceGroup is not implemented.
func (h *Handler) PartialBulkUnlinkUserResourceGroup(_ context.Context, _ gen.PartialBulkUnlinkUserResourceGroupRequestObject) (gen.PartialBulkUnlinkUserResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "PartialBulkUnlinkUserResourceGroup")
}

// AdminSearchUserResourceGroups is not implemented.
func (h *Handler) AdminSearchUserResourceGroups(_ context.Context, _ gen.AdminSearchUserResourceGroupsRequestObject) (gen.AdminSearchUserResourceGroupsResponseObject, error) {
	return nil, notImplemented(errcode.Search, "AdminSearchUserResourceGroups")
}

// UnlinkUserResourceGroup is not implemented.
func (h *Handler) UnlinkUserResourceGroup(_ context.Context, _ gen.UnlinkUserResourceGroupRequestObject) (gen.UnlinkUserResourceGroupResponseObject, error) {
	return nil, notImplemented(errcode.Update, "UnlinkUserResourceGroup")
}

func notImplemented(op errcode.Operation, name string) error {
	return errcode.NewEntity(resourcegroup.Type(), op, errcode.NotImplemented).WithMsg(name + " is not implemented")
}
