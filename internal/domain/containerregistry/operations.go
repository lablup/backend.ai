package containerregistry

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a container registry server the gate decides and the audit record
// names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_container_registry", errcode.Create)}
}

// GetOperation is the get of one server.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_container_registry", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_container_registries", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_container_registries", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_container_registries", errcode.Search)}
}

// UpdateOperation is the update of one server.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_container_registry", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_container_registries", errcode.Update)}
}

// PurgeOperation is the purge request of one server.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_container_registry", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge request.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_container_registries", errcode.Purge)}
}

// ListTypesOperation is the list of the types of the container registry servers.
func ListTypesOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "list_container_registry_types", errcode.Search)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
