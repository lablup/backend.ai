package idlechecker

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an idle checker the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_idle_checker", errcode.Create)}
}

// GetOperation is the get of one idle checker.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_idle_checker", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_idle_checkers", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_idle_checkers", errcode.Search)}
}

// UpdateOperation is the update of one idle checker.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_idle_checker", errcode.Update)}
}

// PurgeOperation is the purge of one idle checker.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_idle_checker", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_idle_checkers", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_idle_checkers", errcode.Purge)}
}

// LinkOperation is the link of a scope of the type and an idle checker. The permission is
// asked of both ends.
func LinkOperation(t ScopeType) rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionCreate, "link_"+string(t)+"_idle_checker", errcode.Create)}
}

// UnlinkOperation is the unlink. Only the scope is asked, for the permission of a soft delete.
func UnlinkOperation(t ScopeType) rbac.SingleOp {
	return rbac.SingleOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "unlink_"+string(t)+"_idle_checker", errcode.Purge)}
}

// EnableOperation is the enable of a binding. Only the scope is asked.
func EnableOperation(t ScopeType) rbac.SingleOp {
	return rbac.SingleOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "enable_"+string(t)+"_idle_checker", errcode.Update)}
}

// DisableOperation is the disable of a binding. Only the scope is asked.
func DisableOperation(t ScopeType) rbac.SingleOp {
	return rbac.SingleOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "disable_"+string(t)+"_idle_checker", errcode.Update)}
}

// PartialBulkUnlinkOperation is the partial bulk unlink. Only the scope of each pair is asked.
func PartialBulkUnlinkOperation(t ScopeType) rbac.BulkOp {
	return rbac.BulkOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "partial_bulk_unlink_"+string(t)+"_idle_checkers", errcode.Purge)}
}

// PartialBulkEnableOperation is the partial bulk enable.
func PartialBulkEnableOperation(t ScopeType) rbac.BulkOp {
	return rbac.BulkOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "partial_bulk_enable_"+string(t)+"_idle_checkers", errcode.Update)}
}

// PartialBulkDisableOperation is the partial bulk disable.
func PartialBulkDisableOperation(t ScopeType) rbac.BulkOp {
	return rbac.BulkOp{Operation: scopeOperation(t, rbac.PermissionSoftDelete, "partial_bulk_disable_"+string(t)+"_idle_checkers", errcode.Update)}
}

// ScopeListOperation is the list of the bindings under each of several scopes: the bit for
// the idle checker type in each scope, each decided on its own.
func ScopeListOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_scope_idle_checkers", errcode.Search)}
}

// ListSessionChecksOperation is the list of the checks under several sessions. The permission
// is asked of each session.
func ListSessionChecksOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: sessionOperation(rbac.PermissionRead, "list_session_idle_checks", errcode.Search)}
}

// ExcludeSessionChecksOperation is the partial bulk exclude of sessions from checkers: the
// update of each session.
func ExcludeSessionChecksOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: sessionOperation(rbac.PermissionUpdate, "partial_bulk_exclude_session_idle_checks", errcode.Update)}
}

// IncludeSessionChecksOperation is the partial bulk include of sessions in checkers: the
// update of each session.
func IncludeSessionChecksOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: sessionOperation(rbac.PermissionUpdate, "partial_bulk_include_session_idle_checks", errcode.Update)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

func scopeOperation(t ScopeType, p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: t.EntityType(), Permission: p, ActionName: action, CodeOperation: code}
}

func sessionOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.SessionKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}
