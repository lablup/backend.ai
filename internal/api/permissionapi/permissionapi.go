// Package permissionapi holds what the REST handlers and the GraphQL resolvers of the
// permission share: the interface of the store operations they call, the conversion of the
// operation of a permission and the lists of the permission matrix.
package permissionapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/role"
)

// Ops are the operations of the permissions of a role the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	Add(ctx context.Context, in permission.AddInput) (permission.AddResult, error)
	Remove(ctx context.Context, ids []uuid.UUID) (permission.RemoveResult, error)
	Replace(ctx context.Context, in permission.ReplaceInput) ([]permission.Permission, error)
	GlobalSearch(ctx context.Context, in permission.SearchInput) (query.Result[permission.Permission], error)
	ListByRole(ctx context.Context, in permission.RoleListInput) (permission.RoleLists, error)
	Held(ctx context.Context, queries []permission.HeldQuery) ([]permission.Held, error)
	ScopedSearch(ctx context.Context, scopes []permission.Scope, in permission.SearchInput) (query.Result[permission.Permission], error)
}

// RoleGetter reads the role a replace of permissions answers with.
type RoleGetter interface {
	Get(ctx context.Context, id entity.RoleID) (role.Role, error)
}

// Stores are the operations the REST handlers call.
type Stores struct {
	Permissions Ops
	Roles       RoleGetter
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(entity.RoleKind{}.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// BitName is the name of an operation in the API: read, update, create, soft_delete or
// hard_delete. A stored bit that is no operation is an internal error, never read as another.
func BitName(b rbac.Permission) (string, error) {
	switch b {
	case rbac.PermissionRead:
		return "read", nil
	case rbac.PermissionUpdate:
		return "update", nil
	case rbac.PermissionCreate:
		return "create", nil
	case rbac.PermissionSoftDelete:
		return "soft_delete", nil
	case rbac.PermissionHardDelete:
		return "hard_delete", nil
	}
	return "", errcode.NewEntity(entity.RoleKind{}.Type(), errcode.Read, errcode.Internal).WithMsg(fmt.Sprintf("%d is not a permission", b))
}

// ParseBit is the operation of a name in the API.
func ParseBit(name string) (rbac.Permission, bool) {
	for _, b := range permission.Bits() {
		if n, err := BitName(b); err == nil && n == name {
			return b, true
		}
	}
	return 0, false
}

// ScopeEntity is one pair of a scope type and an entity type of the permission matrix.
type ScopeEntity struct {
	ScopeType  string
	EntityType string
}

// ScopeEntityCombinations are the pairs a permission can be given for, sorted.
func ScopeEntityCombinations() []ScopeEntity {
	var out []ScopeEntity
	for _, s := range permission.ScopeTypes() {
		for _, t := range permission.PermissionTypes() {
			if permission.AllowedIn(s, t) {
				out = append(out, ScopeEntity{ScopeType: string(s), EntityType: t})
			}
		}
	}
	return out
}

// EntityOperation is one pair of an entity type and an operation.
type EntityOperation struct {
	EntityType string
	Bit        rbac.Permission
}

// EntityOperationCombinations are the pairs a permission can give, sorted.
func EntityOperationCombinations() []EntityOperation {
	var out []EntityOperation
	for _, t := range permission.PermissionTypes() {
		for _, b := range permission.Bits() {
			if permission.Allowed(t, b) {
				out = append(out, EntityOperation{EntityType: t, Bit: b})
			}
		}
	}
	return out
}

// MatrixRow is one row of the permission matrix: the operations of an entity type in a scope type.
type MatrixRow struct {
	ScopeType  string
	EntityType string
	Bits       []rbac.Permission
}

// Matrix is the permission matrix: for each scope type, each entity type with its operations.
func Matrix() []MatrixRow {
	var out []MatrixRow
	for _, s := range permission.ScopeTypes() {
		for _, t := range permission.PermissionTypes() {
			if !permission.AllowedIn(s, t) {
				continue
			}
			row := MatrixRow{ScopeType: string(s), EntityType: t}
			for _, b := range permission.Bits() {
				if permission.Allowed(t, b) {
					row.Bits = append(row.Bits, b)
				}
			}
			out = append(out, row)
		}
	}
	return out
}
