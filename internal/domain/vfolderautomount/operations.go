package vfolderautomount

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an auto mount the gate decides and the audit record names.

// CreateOperation is the create of an auto mount in a project or of a user: CREATE of the
// auto mount type in that scope.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_vfolder_auto_mount", errcode.Create)}
}

// GetOperation is the get of one auto mount.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_vfolder_auto_mount", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_vfolder_auto_mounts", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_vfolder_auto_mounts", errcode.Search)}
}

// ScopedSearchOperation is the search of the auto mounts of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_vfolder_auto_mounts", errcode.Search)}
}

// UpdateOperation is the update of one auto mount.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_vfolder_auto_mount", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one auto mount.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_vfolder_auto_mount", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one auto mount. It needs the permission of the soft delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_vfolder_auto_mount", errcode.Restore)}
}

// PurgeOperation is the purge of one auto mount.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_vfolder_auto_mount", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_vfolder_auto_mounts", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_vfolder_auto_mounts", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_vfolder_auto_mounts", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_vfolder_auto_mounts", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
