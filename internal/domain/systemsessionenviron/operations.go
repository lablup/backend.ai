package systemsessionenviron

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a system session environ the gate decides and the audit record names.

// CreateOperation is the create in a domain or a project.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_system_session_environ", errcode.Create)}
}

// PublicCreateOperation is the create of a public environ.
func PublicCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_public_system_session_environ", errcode.Create)}
}

// GetOperation is the get of one system session environ.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_system_session_environ", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_system_session_environs", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_system_session_environs", errcode.Search)}
}

// ScopedSearchOperation is the search in domains and projects.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_system_session_environs", errcode.Search)}
}

// PublicSearchOperation is the search of the public environs.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_public_system_session_environs", errcode.Search)}
}

// UpdateOperation is the update of one system session environ.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_system_session_environ", errcode.Update)}
}

// SoftDeleteOperation is the delete of one system session environ.
func SoftDeleteOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionSoftDelete, "delete_system_session_environ", errcode.SoftDelete)}
}

// RestoreOperation is the restore of one system session environ.
func RestoreOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "restore_system_session_environ", errcode.Restore)}
}

// PurgeOperation is the purge of one system session environ.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_system_session_environ", errcode.Purge)}
}

// PartialBulkSoftDeleteOperation is the partial bulk delete.
func PartialBulkSoftDeleteOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionSoftDelete, "partial_bulk_delete_system_session_environs", errcode.SoftDelete)}
}

// PartialBulkRestoreOperation is the partial bulk restore.
func PartialBulkRestoreOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_restore_system_session_environs", errcode.Restore)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_system_session_environs", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
