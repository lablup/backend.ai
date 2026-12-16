package permission

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Permission is one row of `permissions`. FieldPaths lists the paths of the row when AllFields
// is false.
type Permission struct {
	ID         uuid.UUID
	RoleID     entity.RoleID
	EntityType string
	Bit        rbac.Permission
	AllFields  bool
	FieldPaths []string
	CreatedAt  time.Time
}

// Item is one permission a request names: an entity type and an operation.
type Item struct {
	EntityType string
	Bit        rbac.Permission
}

// AddInput is the permissions a partial bulk add gives to one role.
type AddInput struct {
	RoleID entity.RoleID
	Items  []Item
}

// ReplaceInput is the whole list of permissions a role holds after a replace. ExpectedUpdatedAt,
// when set, has to equal `roles.updated_at`.
type ReplaceInput struct {
	RoleID            entity.RoleID
	Items             []Item
	ExpectedUpdatedAt *time.Time
}

// Failure is one permission a partial bulk add or remove did not process.
type Failure struct {
	EntityType string
	Bit        rbac.Permission
	ID         uuid.UUID
	Err        error
}

// AddResult is the answer of an add: the permissions it created and the ones it did not.
type AddResult struct {
	Successes []Permission
	Failed    []Failure
}

// RemoveResult is the answer of a partial bulk remove: each permission as it was before.
type RemoveResult = query.Partial[uuid.UUID, Permission]

// HeldQuery asks the permissions the acting user holds on an entity type in a scope.
type HeldQuery struct {
	ScopeType  entity.Type
	ScopeID    uuid.UUID
	EntityType string
}

// Held is the answer of a HeldQuery: the operations the roles of the scope give.
type Held struct {
	HeldQuery
	Bits []rbac.Permission
}
