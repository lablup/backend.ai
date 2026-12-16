package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// StorageVolumePair is one resource group and one storage volume, the two ends of a relation.
type StorageVolumePair struct {
	ResourceGroupID entity.ResourceGroupID
	StorageVolumeID entity.StorageVolumeID
}

// Ends are the two entities the permission is asked of for a pair.
func (p StorageVolumePair) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{p.ResourceGroupID.Runtime(), p.StorageVolumeID.Runtime()}
}

// StorageVolumeRelation is a relation of a resource group and a storage volume the group may
// use. Enabled tells whether the group may use the volume now, and IsDefault whether the
// volume is the default one of the group. One volume of a group is.
type StorageVolumeRelation struct {
	StorageVolumePair
	Enabled   bool
	IsDefault bool
}

// StorageVolumeLinkInput is the input of a link. A nil IsDefault is false.
type StorageVolumeLinkInput struct {
	StorageVolumePair
	IsDefault *bool
}

// StorageVolumeUpdateInput is the input of an update. A nil IsDefault changes nothing.
type StorageVolumeUpdateInput struct {
	StorageVolumePair
	IsDefault *bool
}

// StorageVolumeFilter is the filter of the relations of resource groups and storage volumes.
// The conditions that are set apply together, and And, Or and Not nest filters. The list under
// a resource group sets no And, Or or Not.
type StorageVolumeFilter struct {
	ResourceGroupID *query.UUIDFilter
	StorageVolumeID *query.UUIDFilter
	Enabled         *bool
	IsDefault       *bool

	And []StorageVolumeFilter
	Or  []StorageVolumeFilter
	Not []StorageVolumeFilter
}

// StorageVolumeSearchInput is the input of the search of the relations of every resource group.
type StorageVolumeSearchInput struct {
	Filter StorageVolumeFilter
	Page   query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in StorageVolumeSearchInput) OffsetPage() query.Page { return in.Page }

// StorageVolumeListInput is the input of the list of the relations under several resource
// groups. Each resource group has its own page: Filter, Page and Skip apply to each of them.
type StorageVolumeListInput struct {
	ResourceGroups []entity.ResourceGroupID
	Filter         StorageVolumeFilter
	Page           query.Page
	Skip           query.Skip
}

// StorageVolumeList is the page of the relations under one resource group.
type StorageVolumeList struct {
	ResourceGroupID entity.ResourceGroupID
	Page            query.Result[StorageVolumeRelation]
}

// LinkStorageVolumeOperation is the link of one resource group and one storage volume. The
// permission is asked of both ends.
func LinkStorageVolumeOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionCreate, "link_resource_group_storage_volume", errcode.Create)}
}

// UnlinkStorageVolumeOperation is the unlink of one resource group and one storage volume, a
// purge of the relation row. The permission is that of a soft delete on both ends.
func UnlinkStorageVolumeOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "unlink_resource_group_storage_volume", errcode.Purge)}
}

// UpdateStorageVolumeOperation is the update of the default mark of a relation. The permission
// is asked of both ends.
func UpdateStorageVolumeOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionUpdate, "update_resource_group_storage_volume", errcode.Update)}
}

// EnableStorageVolumeOperation is the enable of a relation, which a soft delete disables. The
// permission is that of a soft delete on both ends.
func EnableStorageVolumeOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "enable_resource_group_storage_volume", errcode.Update)}
}

// DisableStorageVolumeOperation is the disable of a relation. The permission is that of a soft
// delete on both ends.
func DisableStorageVolumeOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionSoftDelete, "disable_resource_group_storage_volume", errcode.Update)}
}

// BulkGetStorageVolumesOperation is the read of the relations of several pairs, which the
// `node` of a relation asks. The permission is asked of both ends of each pair.
func BulkGetStorageVolumesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_resource_group_storage_volumes", errcode.Read)}
}

// SearchStorageVolumesOperation is the global search of the relations.
func SearchStorageVolumesOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_resource_group_storage_volumes", errcode.Search)}
}

// ListStorageVolumesOperation is the list of the relations under several resource groups. The
// permission is asked of each resource group and of the storage volume of each relation.
func ListStorageVolumesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_resource_group_storage_volumes", errcode.Search)}
}
