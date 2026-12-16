package permission

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Filter selects permissions. The conditions that are set apply together.
type Filter struct {
	FieldID    *query.UUIDFilter
	RoleID     *query.UUIDFilter
	EntityType *query.StringFilter
	Bit        *query.EnumFilter[int]
	AllFields  *bool
	CreatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a property a search sorts by.
type OrderField int

// OrderCreatedAt sorts by id, which the primary key serves. A v7 id is in time order; an id
// moved from the previous schema is a v4 and is not.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of a search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns the page of the search.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// Scope is a role whose permissions a scoped search reads.
type Scope struct{ ID entity.RuntimeID }

// Runtime returns the scope as the gate takes it.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// RoleListInput is the input of the list of the permissions under several roles. Each role has
// its own page: Filter, Order, Page and Skip apply to each of them.
type RoleListInput struct {
	Roles  []entity.RoleID
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// RoleList is the page of the permissions of one role.
type RoleList struct {
	RoleID entity.RoleID
	Page   query.Result[Permission]
}

// RoleLists is the answer of the list under several roles: one page for each role the acting
// user may read, and the roles it may not in Failed.
type RoleLists = query.Partial[entity.RoleID, RoleList]

// ListByRoleOperation is the list of the permissions under several roles: READ of each role.
func ListByRoleOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_permissions_of_roles", errcode.Search)}
}
