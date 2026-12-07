package domain

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a domain the gate decides and the audit record names. A single
// operation is decided on one domain, a bulk one on each domain of the request, and a
// global one on the domain entity as a whole (it needs no id).

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_domain", errcode.Create)}
}

// GetOperation is the get of one domain.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_domain", errcode.Read)}
}

// LookupOperation is the lookup of a domain by its name.
func LookupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "lookup_domain", errcode.Read)}
}

// LookupNamesOperation is the lookup of domains by their names.
func LookupNamesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_lookup_domains", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_domains", errcode.Read)}
}

// HistoryOperation is the read of the transition history of one domain.
func HistoryOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_domain_history", errcode.Read)}
}

// SearchOperation is the admin search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_domains", errcode.Search)}
}

// UpdateOperation is the update of one domain.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_domain", errcode.Update)}
}

// SoftDeleteOperation is the soft delete of one domain.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_domain", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one domain. It needs the permission of the soft
// delete.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "restore_domain", errcode.Restore)}
}

// PurgeOperation is the purge request of one domain.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_domain", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_domains", errcode.Update)}
}

// PartialBulkSoftDeleteOperation is the partial bulk soft delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_domains", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_restore_domains", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_domains", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
