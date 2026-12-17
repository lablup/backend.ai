package user

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the user search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	Username         *query.StringFilter
	Email            *query.StringFilter
	FullName         *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	DomainID         *query.UUIDFilter
	ResourcePolicyID *query.UUIDFilter
	StoragePolicyID  *query.UUIDFilter
	StorageProfileID *query.UUIDFilter
	SessionProfileID *query.UUIDFilter
	Role             *query.EnumFilter[Role]
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	IsActive         *bool
	EmailVerified    *bool
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter

	NeedPasswordChange *bool
	TOTPActivated      *bool
	TOTPActivatedAt    *query.TimeFilter
	ContainerUID       *query.IntFilter
	ContainerMainGid   *query.IntFilter

	// Domain, Projects and Roles are the conditions on the related rows of the user, Labels
	// the condition on its labels.
	Domain   *query.Relation[DomainFilter]
	Projects *query.Relation[ProjectFilter]
	Roles    *query.Relation[RoleFilter]
	Labels   *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// DomainFilter is the condition on the domain of a user. The conditions that are set apply
// together.
type DomainFilter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	Description  *query.StringFilter
	State        *query.EnumFilter[lifecycle.State]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
}

// ProjectFilter is the condition on a project of a user. The conditions that are set apply
// together. The project type is the string of the project entity: this package does not
// import it.
type ProjectFilter struct {
	EntityID         *query.UUIDFilter
	Name             *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	Type             *query.EnumFilter[string]
	DomainID         *query.UUIDFilter
	ResourcePolicyID *query.UUIDFilter
	StoragePolicyID  *query.UUIDFilter
	StorageProfileID *query.UUIDFilter
	SessionProfileID *query.UUIDFilter
	CreatorID        *query.UUIDFilter
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
}

// RoleFilter is the condition on a role granted to a user. The conditions that are set apply
// together.
type RoleFilter struct {
	RoleID    *query.UUIDFilter
	UserID    *query.UUIDFilter
	GrantedBy *query.UUIDFilter
	GrantedAt *query.TimeFilter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready users only.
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

// OrderField is a field the user search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderUsername
	OrderEmail
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopeKind is the kind of a scope of a user search.
type ScopeKind int

// The scope kinds a user search takes.
const (
	ScopeDomain ScopeKind = iota
	ScopeProject
	ScopeRole
)

// Scope is a domain, a project or a role the scoped search of users is limited to. Make it with
// DomainScope, ProjectScope or RoleScope.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// DomainScope is the scope of a domain: the users of the domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: ScopeDomain, ID: id.Runtime()} }

// ProjectScope is the scope of a project: the users the project holds.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: ScopeProject, ID: id.Runtime()} }

// RoleScope is the scope of a role: the users the role is granted to.
func RoleScope(id entity.RoleID) Scope { return Scope{Kind: ScopeRole, ID: id.Runtime()} }

// CursorInput is the input of the cursor search of users.
type CursorInput struct {
	Filter Filter
	// First is the page size; nil is the default.
	First *int
	After *string
}

// CursorAfter returns After.
func (in CursorInput) CursorAfter() *string { return in.After }

// CursorItem is a user of a cursor page with the cursor of its position.
type CursorItem struct {
	Cursor string
	User   User
}

// CursorPage is one page of the cursor search of users.
type CursorPage struct {
	Items   []CursorItem
	HasNext bool
}

// GroupField is a field the user aggregate groups by.
type GroupField int

// The group fields. Role and State are enum groups, CreatedAt is a time group that takes an
// interval and a time zone.
const (
	GroupDomain GroupField = iota
	GroupRole
	GroupState
	GroupIsActive
	GroupCreatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt }

// AggregatePart is the part of a group an aggregate orders by: the key of a group field
// (PartDomain to PartCreatedAt, which the aggregate must group by) or the number of users of a
// group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartDomain AggregatePart = iota
	PartRole
	PartState
	PartIsActive
	PartCreatedAt
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search, so the
// count of the total equals the total of a search with the same filter: a filter with no state
// condition covers the ready users only.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first. Nil orders by the group
	// keys ascending.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}
