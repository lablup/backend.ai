package bootstrapscript

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a bootstrap script the gate decides and the audit record names. A script
// is a field of its user: the permission is a bit of the owner user.

func userOp(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateOperation is the create of a script: an update of the owner user.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "create_bootstrap_script", errcode.Create)}
}

// GetOperation is the get of a script: an update of the owner user.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "get_bootstrap_script", errcode.Read)}
}

// BulkGetOperation is the partial bulk get of scripts by id: an update of the owner user of each.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: userOp(rbac.PermissionUpdate, "bulk_get_bootstrap_scripts", errcode.Read)}
}

// SearchRevisionsOperation is the search of the revisions of a script: an update of the owner user.
func SearchRevisionsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "search_bootstrap_script_revisions", errcode.Search)}
}

// BulkGetRevisionsOperation is the partial bulk get of revisions by id: an update of the owner user of each.
func BulkGetRevisionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: userOp(rbac.PermissionUpdate, "bulk_get_bootstrap_script_revisions", errcode.Read)}
}

// ScopedSearchOperation is the read of the scripts of a user: a read of the user.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionRead, "search_bootstrap_scripts", errcode.Search)}
}

// SearchOperation is the global read of the scripts.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{EntityType: Type(), Permission: rbac.PermissionRead, ActionName: "search_bootstrap_scripts", CodeOperation: errcode.Search}}
}

// AddRevisionOperation is the add of a revision: an update of the owner user.
func AddRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "add_bootstrap_script_revision", errcode.Update)}
}

// SwitchDefaultOperation is the switch of the default script of the owner user.
func SwitchDefaultOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "switch_default_bootstrap_script", errcode.Update)}
}

// UnsetDefaultOperation is the unset of the default script of the owner user.
func UnsetDefaultOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "unset_default_bootstrap_script", errcode.Update)}
}

// PurgeOperation is the purge of a script: an update of the owner user.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: userOp(rbac.PermissionUpdate, "purge_bootstrap_script", errcode.Purge)}
}
