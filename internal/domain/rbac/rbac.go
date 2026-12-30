// Package rbac holds the system roles, the permission bits and the operation shapes.
package rbac

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// SystemRole is the system-wide role of a user. The zero value is RoleUnknown,
// which holds no role.
type SystemRole int

// The system roles.
const (
	RoleUnknown SystemRole = iota
	Superadmin
	Monitor
	User
)

// Permission is a bitmask of operations. The bit values up to PermissionHardDelete are those
// of ai.backend.common.data.permission.types.Permission.
type Permission uint16

// The permission bits.
const (
	PermissionNone       Permission = 0
	PermissionRead       Permission = 1 << 0
	PermissionUpdate     Permission = 1 << 1
	PermissionCreate     Permission = 1 << 2
	PermissionSoftDelete Permission = 1 << 3
	PermissionHardDelete Permission = 1 << 4
	// PermissionUse is the use of the apps of an entity. It is apart from UPDATE and only some
	// entity types have it (permission.BitsOf).
	PermissionUse Permission = 1 << 5
)

// PermissionFull returns every operation, the ones an entity type does not have included.
func PermissionFull() Permission {
	return PermissionRead | PermissionUpdate | PermissionCreate | PermissionSoftDelete | PermissionHardDelete | PermissionUse
}

// Covers reports whether p holds every bit of required.
func (p Permission) Covers(required Permission) bool { return required&^p == PermissionNone }

// Operation names what a request does to an entity type and what it requires.
type Operation struct {
	EntityType entity.Type
	Permission Permission
	ActionName string
	// CodeOperation is the operation segment of the error_code `{domain}_{operation}_{detail}`
	// of an error that refuses or rejects the operation.
	CodeOperation errcode.Operation
	// SelfOnly narrows a Single or Bulk decision whose entity is the owner of a field: it passes
	// only for the acting user itself, decided by the bits as usual, and for a superadmin. A
	// monitor passes no other user's read. The other shapes do not read it.
	SelfOnly bool
}

// The operation types name the access form of an operation. A Gate method takes the type
// of its form, so an operation decided by the wrong method does not compile.
type (
	// SingleOp is an operation on one entity.
	SingleOp struct{ Operation }
	// BulkOp is an operation on each entity of a list.
	BulkOp struct{ Operation }
	// GlobalOp is an operation outside the permission graph.
	GlobalOp struct{ Operation }
	// ScopeOp is an operation within scopes.
	ScopeOp struct{ Operation }
	// RelationOp is an operation that relates entities: every entity it touches needs the bit.
	RelationOp struct{ Operation }
	// MembershipOp is an operation on the members of a project: the bit for the user entity
	// type in the project.
	MembershipOp struct{ Operation }
	// SuperadminOp is an operation only a superadmin may run, whatever bits a role holds.
	SuperadminOp struct{ Operation }
)

// BulkDecision splits the entities of a bulk operation into those the acting user may
// run it on and those it may not.
type BulkDecision struct {
	Allowed, Denied []entity.RuntimeID
}
