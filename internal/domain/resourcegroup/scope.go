package resourcegroup

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Scope is one scope of the scoped search: a domain, a project or a user. Make it with
// DomainScope, ProjectScope or UserScope.
type Scope struct {
	id entity.RuntimeID
}

// Runtime returns the scope as an entity id.
func (s Scope) Runtime() entity.RuntimeID { return s.id }

// DomainScope is the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{id: id.Runtime()} }

// ProjectScope is the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{id: id.Runtime()} }

// UserScope is the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{id: id.Runtime()} }

// ScopedSearchOperation is the search of the resource groups the scopes reach: the bit for the
// resource group type in each scope.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_resource_groups", errcode.Search)}
}
