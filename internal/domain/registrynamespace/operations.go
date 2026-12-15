package registrynamespace

import (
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

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
