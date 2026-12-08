// Package rbac holds the principal of a request, the permission bits and the operation shapes.
package rbac

import (
	"context"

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

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID   entity.UserID
	Role     SystemRole
	DomainID entity.DomainID
}

type principalKey struct{}

// WithPrincipal returns a context carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal in ctx. The bool is false when there is none.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Permission is a bitmask of operations. The bit values are those of
// ai.backend.common.data.permission.types.Permission.
type Permission uint16

// The permission bits.
const (
	PermissionNone       Permission = 0
	PermissionRead       Permission = 1 << 0
	PermissionUpdate     Permission = 1 << 1
	PermissionCreate     Permission = 1 << 2
	PermissionSoftDelete Permission = 1 << 3
	PermissionHardDelete Permission = 1 << 4
)

// PermissionFull returns every operation.
func PermissionFull() Permission {
	return PermissionRead | PermissionUpdate | PermissionCreate | PermissionSoftDelete | PermissionHardDelete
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
	// MembershipOp is an operation that moves one entity into scopes or out of them: the
	// entity and every scope need the bit.
	MembershipOp struct{ Operation }
	// PublicOp is an operation open to every authenticated user.
	PublicOp struct{ Operation }
)

// BulkDecision splits the entities of a bulk operation into those the principal may
// run it on and those it may not.
type BulkDecision struct {
	Allowed, Denied []entity.RuntimeID
}
