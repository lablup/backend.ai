package modelcard

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a model card the gate decides and the audit record names.

// CreateOperation is the create, decided in the scope of the project.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_model_card", errcode.Create)}
}

// GetOperation is the get of one model card.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_model_card", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_model_cards", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_model_cards", errcode.Search)}
}

// ScopedSearchOperation is the search of the model cards of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_model_cards", errcode.Search)}
}

// UpdateOperation is the update of one model card.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_model_card", errcode.Update)}
}

// PurgeOperation is the purge of one model card.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_model_card", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_model_cards", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_model_cards", errcode.Purge)}
}

// VFolderReadOperation is the READ of the virtual folder a create or an update refers to.
func VFolderReadOperation(op errcode.Operation) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.VFolderKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_vfolder_for_model_card", CodeOperation: op,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
