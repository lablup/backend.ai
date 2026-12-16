package resourceslottype

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a resource slot type the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_resource_slot_type", errcode.Create)}
}

// GetOperation is the get of one resource slot type.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_resource_slot_type", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_resource_slot_types", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_resource_slot_types", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_resource_slot_types", errcode.Search)}
}

// PublicSearchOperation is the search in the public scope.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "public_search_resource_slot_types", errcode.Search)}
}

// UpdateOperation is the update of one resource slot type.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_resource_slot_type", errcode.Update)}
}

// PurgeOperation is the purge of one resource slot type.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_resource_slot_type", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_resource_slot_types", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_resource_slot_types", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
