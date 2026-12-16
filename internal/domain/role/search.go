package role

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Filter is the filter of the role search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	Description  *query.StringFilter
	Source       *query.EnumFilter[Source]
	State        *query.EnumFilter[lifecycle.State]
	AutoAssign   *bool
	ScopeType    *query.StringFilter
	ScopeID      *query.UUIDFilter
	RolePresetID *query.UUIDFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
	Labels       *query.EntityLabelRelationFilter

	// Users is the condition on the users the role is granted to.
	Users *UserRelationFilter
	// HasPermissions is the condition on the permissions of the role, as the Permission
	// filter of the store of permissions.
	Permissions *PermissionRelation
	// RolePreset is the condition on the role preset the role was made from.
	RolePreset *PresetRelation

	And []Filter
	Or  []Filter
	Not []Filter
}

// PermissionRelation is the condition of a role search on the permissions of the role.
type PermissionRelation struct {
	Some, Every, None *PermissionFilter
	Exists            *bool
}

// PermissionFilter is the filter on the fields of a permission under a role.
type PermissionFilter struct {
	FieldID *query.UUIDFilter
	// RoleID applies together with the role the permission is under.
	RoleID     *query.UUIDFilter
	EntityType *query.StringFilter
	Permission *query.EnumFilter[int]
	AllFields  *bool
	CreatedAt  *query.TimeFilter
}

// PresetRelation is the condition of a role search on the role preset of the role.
type PresetRelation struct {
	Some, Every, None *PresetFilter
	Exists            *bool
}

// PresetFilter is the filter on the fields of the role preset of a role.
type PresetFilter struct {
	EntityID          *query.UUIDFilter
	Name              *query.StringFilter
	ScopeType         *query.StringFilter
	ScopeID           *query.UUIDFilter
	AutoAssign        *bool
	AutoAssignToOwner *bool
	State             *query.EnumFilter[lifecycle.State]
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready roles only.
func (f Filter) HasState() bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if n.HasState() {
				return true
			}
		}
	}
	return false
}

// OrderField is a field the role search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the role search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// CursorInput is the input of the cursor search of roles.
type CursorInput struct {
	Filter Filter
	// First is the page size; nil is the default.
	First *int
	After *string
}

// CursorAfter returns After.
func (in CursorInput) CursorAfter() *string { return in.After }

// Scope is a domain, a project or a user the scoped search of roles is limited to.
type Scope struct{ ID entity.RuntimeID }

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// UserFilter is the filter of the role and user relations. The conditions that are set apply
// together, and And, Or and Not nest filters.
type UserFilter struct {
	RoleID    *query.UUIDFilter
	UserID    *query.UUIDFilter
	GrantedBy *query.UUIDFilter
	GrantedAt *query.TimeFilter

	And []UserFilter
	Or  []UserFilter
	Not []UserFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f UserFilter) IsEmpty() bool {
	return !hasOperator(f.RoleID) && !hasOperator(f.UserID) && !hasOperator(f.GrantedBy) && f.GrantedAt == nil &&
		f.And == nil && f.Or == nil && f.Not == nil
}

func hasOperator(f *query.UUIDFilter) bool {
	return f != nil && (f.Equals != nil || f.NotEquals != nil || f.In != nil || f.NotIn != nil)
}

// UserRelationFilter is the condition of a role search on the users the role is granted to.
// Some, Every and None take a filter with at least one condition. Every holds for a role with
// none. Exists true matches a role with a relation and false one with none.
type UserRelationFilter struct {
	Some   *UserFilter
	Every  *UserFilter
	None   *UserFilter
	Exists *bool
}

// UserOrderField is a field the relation search sorts by.
type UserOrderField int

// The relation order fields.
const OrderGrantedAt UserOrderField = iota

// UserSearchInput is the input of the search of the role and user relations.
type UserSearchInput struct {
	Filter UserFilter
	Order  []query.Order[UserOrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in UserSearchInput) OffsetPage() query.Page { return in.Page }

// UserScope is a role or a user the search of the relations is limited to.
type UserScope struct{ ID entity.RuntimeID }

// Runtime returns the entity id of the scope.
func (s UserScope) Runtime() entity.RuntimeID { return s.ID }

// GroupField is a field the role aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupScopeType GroupField = iota
	GroupSource
	GroupState
	GroupRolePreset
	GroupCreatedAt
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartScopeType AggregatePart = iota
	PartSource
	PartState
	PartRolePreset
	PartCreatedAt
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// CursorItem is a role of a cursor page with the cursor of its position.
type CursorItem struct {
	Cursor string
	Role   Role
}

// CursorPage is one page of the cursor search of roles.
type CursorPage struct {
	Items   []CursorItem
	HasNext bool
}

// UserListInput is the input of the list of the relations under several roles. Each role has its
// own page: Filter, Page and Skip apply to each of them.
type UserListInput struct {
	Roles  []entity.RoleID
	Filter UserFilter
	Order  []query.Order[UserOrderField]
	Page   query.Page
	Skip   query.Skip
}

// UserList is the page of the relations of one role.
type UserList struct {
	RoleID entity.RoleID
	Page   query.Result[RoleUser]
}

// UserLists is the answer of the list under several roles: one page for each role the acting
// user may read, and the roles it may not in Failed.
type UserLists = query.Partial[entity.RoleID, UserList]

// ListUsersOperation is the list of the relations under several roles: READ of each role.
func ListUsersOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_role_users_of_roles", errcode.Search)}
}

// PresetRolesInput is the input of the list of the roles made from several role presets. Each
// preset has its own page: Filter, Order, Page and Skip apply to each of them.
type PresetRolesInput struct {
	Presets []entity.RolePresetID
	Filter  Filter
	Order   []query.Order[OrderField]
	Page    query.Page
	Skip    query.Skip
}

// PresetRoles is the page of the roles made from one role preset.
type PresetRoles struct {
	PresetID entity.RolePresetID
	Page     query.Result[Role]
}

// PresetRolesLists is the answer of the list under several presets: one page for each preset the
// acting user may read, and the presets it may not in Failed.
type PresetRolesLists = query.Partial[entity.RolePresetID, PresetRoles]

// ListByPresetOperation is the list of the roles made from several role presets: READ of each
// preset. The roles are read as far as READ of each role allows.
func ListByPresetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.RolePresetKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "list_roles_of_role_presets", CodeOperation: errcode.Search,
	}}
}
