package entityext

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// EntityType is the entity type of the operations below. It has no node in the permission
// graph and no role holds a bit on it, so only a superadmin passes the global decision of an
// enable and a disable.
const EntityType entity.Type = "entity_extension"

// The operations on the enabled state of the entity extensions of every kind. All are global:
// they need no id and are decided on the global singleton.

// EnableOperation is the enable of an entity extension.
func EnableOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "enable_entity_extension", errcode.Update)}
}

// DisableOperation is the disable of an entity extension.
func DisableOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "disable_entity_extension", errcode.Update)}
}

// ListAllOperation is the list that shows the disabled entity extensions too. A superadmin
// and a monitor pass it without a read of the permission graph.
func ListAllOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "list_all_entity_extensions", errcode.Read)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: EntityType, Permission: p, ActionName: action, CodeOperation: code}
}
