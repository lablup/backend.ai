package fairshare

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// DomainShareType is the field type of a domain fair share, the type of its errors and of the
// global read.
func DomainShareType() entity.Type { return entity.DomainFairShareKind{}.FieldType() }

// ProjectShareType is the field type of a project fair share.
func ProjectShareType() entity.Type { return entity.ProjectFairShareKind{}.FieldType() }

// UserShareType is the field type of a user fair share.
func UserShareType() entity.Type { return entity.UserFairShareKind{}.FieldType() }

func operation(t entity.Type, p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: t, Permission: p, ActionName: action, CodeOperation: code}
}

func resourceGroup() entity.Type { return entity.ResourceGroupKind{}.Type() }

// SearchOperation is the global read of the fair shares of the field type t: a superadmin or
// a monitor reads the rows that exist.
func SearchOperation(t entity.Type) rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(t, rbac.PermissionRead, "search_"+actionOf(t)+"s", errcode.Search)}
}

// ScopedSearchOperation is the READ of the resource group that owns the fair shares of the
// field type t.
func ScopedSearchOperation(t entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(resourceGroup(), rbac.PermissionRead, "search_"+actionOf(t)+"s", errcode.Search)}
}

// BulkGetOperation is the READ of the resource group of each fair share a bulk get names.
func BulkGetOperation(t entity.Type) rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(resourceGroup(), rbac.PermissionRead, "bulk_get_"+actionOf(t)+"s", errcode.Read)}
}

// UpdateOperation is the UPDATE of the resource group that owns the fair share of the field
// type t.
func UpdateOperation(t entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(resourceGroup(), rbac.PermissionUpdate, "update_"+actionOf(t)+"_weight", errcode.Update)}
}

// actionOf is the entity part of an action name: the field type, which is in snake case.
func actionOf(t entity.Type) string { return string(t) }
