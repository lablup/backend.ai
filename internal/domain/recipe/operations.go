package recipe

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a recipe the gate decides and the audit record names.

// CreateOperation is the create of a recipe in a project or a user scope.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_recipe", errcode.Create)}
}

// PublicCreateOperation is the create of a public recipe.
func PublicCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_public_recipe", errcode.Create)}
}

// GetOperation is the get of one recipe.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_recipe", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_recipes", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_recipes", errcode.Search)}
}

// ScopedSearchOperation is the search of the recipes of projects and users.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_recipes", errcode.Search)}
}

// PublicSearchOperation is the search of the public recipes.
func PublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "public_search_recipes", errcode.Search)}
}

// VerifyDeviceOperation marks a device of a run configuration as verified.
func VerifyDeviceOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "verify_recipe", errcode.Update)}
}

// UnverifyDeviceOperation removes the mark of VerifyDeviceOperation.
func UnverifyDeviceOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "unverify_recipe", errcode.Update)}
}

// ReferenceReadOperation is the READ of the images and virtual folders a recipe refers to,
// decided for all of them at once. code is the write that names them.
func ReferenceReadOperation(code errcode.Operation) rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionRead, "read_references_for_recipe", code)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}
