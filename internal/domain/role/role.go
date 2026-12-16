package role

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Source is where a role comes from, the value of `roles.source`.
type Source string

// The sources.
const (
	// SourceSystem is a role a role preset declared; a request does not change it.
	SourceSystem Source = "system"
	SourceCustom Source = "custom"
)

// Role is a role as the layers exchange it.
type Role struct {
	ID           entity.RoleID
	Name         string
	Description  *string
	Source       Source
	State        lifecycle.State
	AutoAssign   bool
	ScopeType    entity.Type
	ScopeID      uuid.UUID
	RolePresetID *entity.RolePresetID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Scope returns the scope that owns the role.
func (r Role) Scope() entity.RuntimeID { return entity.RuntimeID{Type: r.ScopeType, UUID: r.ScopeID} }

// Type is the entity type of a role.
func Type() entity.Type { return entity.RoleKind{}.Type() }

// UserPair is one role and one user, the two ends of a relation, and the row of
// `role_user_relations`.
type UserPair struct {
	RoleID entity.RoleID
	UserID entity.UserID
}

// Ends are the two entities the permission is asked of for a pair: the role and the user.
func (p UserPair) Ends() [2]entity.RuntimeID {
	return [2]entity.RuntimeID{p.RoleID.Runtime(), p.UserID.Runtime()}
}

// RoleUser is a role granted to a user, with who granted it and when.
type RoleUser struct {
	UserPair
	// GrantedBy is the user who granted the role, nil for a grant by the system. The user may
	// be deleted since: the column has no foreign key.
	GrantedBy *entity.UserID
	GrantedAt time.Time
}
