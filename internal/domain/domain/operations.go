package domain

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a domain the gate decides and the audit record names. A single
// operation is decided on one domain, a bulk one on each domain of the request, and a
// global one on the domain entity as a whole (it needs no id).

// CreateOperation is the create.
func CreateOperation() rbac.Operation {
	return operation(rbac.Global, rbac.PermissionCreate, "create_domain", errcode.Create)
}

// GetOperation is the get of one domain.
func GetOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionRead, "get_domain", errcode.Read)
}

// SearchOperation is the admin search.
func SearchOperation() rbac.Operation {
	return operation(rbac.Global, rbac.PermissionRead, "search_domains", errcode.Search)
}

// UpdateOperation is the update of one domain.
func UpdateOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionUpdate, "update_domain", errcode.Update)
}

// SoftDeleteOperation is the soft delete of one domain.
func SoftDeleteOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionSoftDelete, "delete_domain", errcode.SoftDelete)
}

// RestoreOperation is the restore of one domain. It needs the permission of the soft
// delete.
func RestoreOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionSoftDelete, "restore_domain", errcode.Restore)
}

// PurgeOperation is the purge request of one domain.
func PurgeOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionHardDelete, "purge_domain", errcode.Purge)
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionUpdate, "partial_bulk_update_domains", errcode.Update)
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionSoftDelete, "partial_bulk_delete_domains", errcode.SoftDelete)
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionSoftDelete, "partial_bulk_restore_domains", errcode.Restore)
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionHardDelete, "partial_bulk_purge_domains", errcode.Purge)
}

func operation(shape rbac.Shape, p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Shape: shape, Permission: p, ActionName: action, ErrOperation: code}
}
