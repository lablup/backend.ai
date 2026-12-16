package resourcepreset

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a resource preset the gate decides and the audit record names.

// CreateOperation is the create of a preset of no resource group. Its gate is the global
// CREATE.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_resource_preset", errcode.Create)}
}

// CreateInGroupOperation is the create of a preset of a resource group: the bit for the
// resource preset type in the group.
func CreateInGroupOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_resource_preset_in_group", errcode.Create)}
}

// GetOperation is the get of one resource preset.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_resource_preset", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_resource_presets", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_resource_presets", errcode.Search)}
}

// ScopedSearchOperation is the search within resource groups: the bit for the resource preset
// type in each group.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_resource_presets", errcode.Search)}
}

// PublicSearchOperation is the search of the presets of no resource group: the bit for the
// resource preset type in the public scope, which every user holds.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "public_search_resource_presets", errcode.Search)}
}

// GroupListOperation is the list of the presets under each of several resource groups: the bit
// for the resource preset type in each group, each decided on its own.
func GroupListOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_resource_group_presets", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_resource_presets", errcode.Search)}
}

// UpdateOperation is the update of one resource preset.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_resource_preset", errcode.Update)}
}

// MoveOperation is the move of one resource preset to another resource group. It needs the
// UPDATE of the preset, and the CREATE in the new group (CreateInGroupOperation) or the global
// CREATE (CreateOperation) for no group.
func MoveOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "move_resource_preset", errcode.Update)}
}

// PurgeOperation is the purge of one resource preset.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_resource_preset", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_resource_presets", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_resource_presets", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
