package metricpresetcategory

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_metric_preset_category", errcode.Create)}
}

// The reads ask no permission: every signed-in user reads a metric preset category.

// GetOperation is the get of one metric preset category.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_metric_preset_category", errcode.Read)}
}

// BulkGetOperation is the bulk get of several metric preset categories.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_metric_preset_categories", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_metric_preset_categories", errcode.Search)}
}

// PublicSearchOperation is the search of every signed-in user.
func PublicSearchOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "public_search_metric_preset_categories", errcode.Search)
}

// UpdateOperation is the update of one metric preset category.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_metric_preset_category", errcode.Update)}
}

// PurgeOperation is the purge of one metric preset category.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_metric_preset_category", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_metric_preset_categories", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
