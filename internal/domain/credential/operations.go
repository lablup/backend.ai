package credential

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a credential the gate decides and the audit record names.

// CreateOperation is the create of a credential in a domain, a project or a user.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_scoped_credential", errcode.Create)}
}

// CreateGlobalOperation is the create of a credential of the global scope.
func CreateGlobalOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_credential", errcode.Create)}
}

// GetOperation is the get of one credential.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_credential", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_credentials", errcode.Read)}
}

// ScopedSearchOperation is the search in the scopes of owners.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_credentials", errcode.Search)}
}

// UpdateOperation is the update of one credential.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_credential", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update. No API calls it; the standard
// operation needs it named.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_credentials", errcode.Update)}
}

// PurgeOperation is the purge request of one credential.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_credential", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_credentials", errcode.Purge)}
}

// ListRegistryCredentialsOperation is the list of the credentials under several servers: the
// permission is asked of each server and of each credential under it.
func ListRegistryCredentialsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: registryType(), Permission: rbac.PermissionRead, ActionName: "list_container_registry_credentials", CodeOperation: errcode.Search,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
