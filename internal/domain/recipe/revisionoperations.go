package recipe

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// AddRevisionOperation is the write of a new revision that becomes the current one.
func AddRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "add_recipe_revision", errcode.Update)}
}

// ActivateRevisionOperation makes a saved revision the current one.
func ActivateRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "activate_recipe_revision", errcode.Update)}
}

// SearchRevisionsOperation is the search of the revisions of one recipe.
func SearchRevisionsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_recipe_revisions", errcode.Search)}
}
