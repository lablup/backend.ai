package deploymentrevisionpreset

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a deployment revision preset the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_deployment_revision_preset", errcode.Create)}
}

// GetOperation is the get of one preset.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_deployment_revision_preset", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_deployment_revision_presets", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_deployment_revision_presets", errcode.Search)}
}

// PublicSearchOperation is the search in the public scope.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "public_search_deployment_revision_presets", errcode.Search)}
}

// UpdateOperation is the update of one preset.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_deployment_revision_preset", errcode.Update)}
}

// PurgeOperation is the purge of one preset.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_deployment_revision_preset", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_deployment_revision_presets", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_deployment_revision_presets", errcode.Purge)}
}

// AvailableSearchOperation is the search of the presets a model card fits, in the public scope.
// The model card READ is a reference of it.
func AvailableSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_model_card_available_presets", errcode.Search)}
}

// ModelCardReadOperation is the READ of the model card the available presets are searched for.
func ModelCardReadOperation(card entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: card, Permission: rbac.PermissionRead, ActionName: "read_model_card_for_available_presets", CodeOperation: errcode.Search,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
