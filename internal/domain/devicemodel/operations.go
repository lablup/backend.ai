package devicemodel

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a device model the gate decides.

// GetOperation is the get of one device model.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation("get_device_model", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation("bulk_get_device_models", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation("search_device_models", errcode.Search)}
}

// PublicSearchOperation is the search in the public scope.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation("public_search_device_models", errcode.Search)}
}

// UpdateOperation is the update of one device model.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: of(rbac.PermissionUpdate, "update_device_model", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: of(rbac.PermissionUpdate, "partial_bulk_update_device_models", errcode.Update)}
}

// PurgeOperation is the purge of one device model.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: of(rbac.PermissionHardDelete, "purge_device_model", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: of(rbac.PermissionHardDelete, "partial_bulk_purge_device_models", errcode.Purge)}
}

// MergeOperation is the decision of a merge on the device model that stays.
func MergeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: of(rbac.PermissionUpdate, "merge_device_model", errcode.Update)}
}

// MergeSourceOperation is the decision of a merge on the device model it removes.
func MergeSourceOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: of(rbac.PermissionHardDelete, "purge_merged_device_model", errcode.Purge)}
}

func operation(action string, code errcode.Operation) rbac.Operation {
	return of(rbac.PermissionRead, action, code)
}

func of(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
