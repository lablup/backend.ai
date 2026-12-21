package storagevolume

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a storage volume the gate decides and the audit record names.

// GetOperation is the get of one volume.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_storage_volume", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_storage_volumes", errcode.Read)}
}

// BulkGetByStorageGroupOperation is the bulk get of volumes decided on the READ of the storage
// group of each volume: the bit is asked on the storage group, not on the volume.
func BulkGetByStorageGroupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType:    entity.StorageGroupKind{}.Type(),
		Permission:    rbac.PermissionRead,
		ActionName:    "bulk_get_storage_volumes_by_storage_group",
		CodeOperation: errcode.Read,
	}}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_storage_volumes", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_storage_volumes", errcode.Search)}
}

// ListOperation is the list under each of several storage backends: the bit for the volume
// type in each backend as a scope.
func ListOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_storage_volumes", errcode.Search)}
}

// ListUnderGroupsOperation is the list under each of several storage groups: the bit for the
// volume type in each storage group as a scope.
func ListUnderGroupsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_storage_volumes_in_groups", errcode.Search)}
}

// UpdateOperation is the update of one volume.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_storage_volume", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_storage_volumes", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one volume.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "soft_delete_storage_volume", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one volume. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_storage_volume", errcode.Restore)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_soft_delete_storage_volumes", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_storage_volumes", errcode.Restore)}
}

// SetStorageGroupOperation is the update of a volume that sets its storage group: a
// superadmin only.
func SetStorageGroupOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: operation(rbac.PermissionUpdate, "set_storage_volume_storage_group", errcode.Update)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
