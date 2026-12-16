package registrynamespace

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a container registry namespace the gate decides and the audit record
// names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_container_registry_namespace", errcode.Create)}
}

// GetOperation is the get of one namespace.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_container_registry_namespace", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_container_registry_namespaces", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_container_registry_namespaces", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_container_registry_namespaces", errcode.Search)}
}

// UpdateOperation is the update of one namespace.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_container_registry_namespace", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_container_registry_namespaces", errcode.Update)}
}

// UpdateIsGlobalOperation is the change of is_global of one namespace.
func UpdateIsGlobalOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_container_registry_namespace_is_global", errcode.Update)}
}

// PartialBulkUpdateIsGlobalOperation is the partial bulk change of is_global.
func PartialBulkUpdateIsGlobalOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_container_registry_namespace_is_global", errcode.Update)}
}

// PurgeOperation is the purge request of one namespace.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_container_registry_namespace", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_container_registry_namespaces", errcode.Purge)}
}

// ScopedSearchOperation is the search of the namespaces of domains and projects.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_container_registry_namespaces", errcode.Search)}
}

// ListRegistryNamespacesOperation is the list of the namespaces under several servers. The
// permission is asked of each server and of each namespace under it.
func ListRegistryNamespacesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.ContainerRegistryKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "list_container_registry_namespaces", CodeOperation: errcode.Search,
	}}
}

// ListCredentialNamespacesOperation is the list of the namespaces several credentials reach.
// The permission is asked of each credential and of each namespace under it.
func ListCredentialNamespacesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.CredentialKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "list_credential_namespaces", CodeOperation: errcode.Search,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
