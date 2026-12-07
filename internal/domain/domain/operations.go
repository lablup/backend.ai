package domain

import "github.com/lablup/backend.ai/internal/domain/rbac"

// The operations of a domain the gate decides and the audit record names. A single
// operation is decided on one domain, a bulk one on each domain of the request, and a
// global one on the domain entity as a whole (it needs no id).

// CreateOperation is the create.
func CreateOperation() rbac.Operation {
	return operation(rbac.Global, rbac.PermissionCreate, "domain:create")
}

// GetOperation is the get of one domain.
func GetOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionRead, "domain:get")
}

// SearchOperation is the admin search.
func SearchOperation() rbac.Operation {
	return operation(rbac.Global, rbac.PermissionRead, "domain:admin-search")
}

// UpdateOperation is the update of one domain.
func UpdateOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionUpdate, "domain:update")
}

// SoftDeleteOperation is the soft delete of one domain.
func SoftDeleteOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionSoftDelete, "domain:soft-delete")
}

// RestoreOperation is the restore of one domain. It needs the permission of the soft
// delete.
func RestoreOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionSoftDelete, "domain:restore")
}

// PurgeOperation is the purge request of one domain.
func PurgeOperation() rbac.Operation {
	return operation(rbac.SingleEntity, rbac.PermissionHardDelete, "domain:purge")
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionUpdate, "domain:partial-bulk-update")
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionSoftDelete, "domain:partial-bulk-soft-delete")
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionSoftDelete, "domain:partial-bulk-restore")
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.Operation {
	return operation(rbac.Bulk, rbac.PermissionHardDelete, "domain:partial-bulk-purge")
}

func operation(shape rbac.Shape, p rbac.Permission, action string) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Shape: shape, Permission: p, ActionName: action}
}
