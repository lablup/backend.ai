package project

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the project search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	Name             *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	Type             *query.EnumFilter[Kind]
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

	// Domain, Users and ContainerRegistries are the conditions on the related rows of the
	// project, Labels the condition on its labels.
	Domain              *query.Relation[DomainFilter]
	Users               *query.Relation[UserFilter]
	ContainerRegistries *query.Relation[RegistryFilter]
	Labels              *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// DomainFilter is the condition on the domain of a project. The conditions that are set apply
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

// UserFilter is the condition on a user of a project. The conditions that are set apply
// together. The user states are the strings of the user entity: this package does not import it.
type UserFilter struct {
	EntityID           *query.UUIDFilter
	Username           *query.StringFilter
	Email              *query.StringFilter
	FullName           *query.StringFilter
	Description        *query.StringFilter
	IntegrationName    *query.StringFilter
	DomainID           *query.UUIDFilter
	ResourcePolicyID   *query.UUIDFilter
	StoragePolicyID    *query.UUIDFilter
	StorageProfileID   *query.UUIDFilter
	SessionProfileID   *query.UUIDFilter
	Role               *query.EnumFilter[string]
	State              *query.EnumFilter[lifecycle.State]
	DesiredState       *query.EnumFilter[lifecycle.DesiredState]
	IsActive           *bool
	EmailVerified      *bool
	NeedPasswordChange *bool
	TOTPActivated      *bool
	TOTPActivatedAt    *query.TimeFilter
	ContainerUID       *query.IntFilter
	ContainerMainGid   *query.IntFilter
	CreatedAt          *query.TimeFilter
	UpdatedAt          *query.TimeFilter
}

// RegistryFilter is the condition on a relation between a project and a container registry
// namespace. The conditions that are set apply together.
type RegistryFilter struct {
	ProjectID   *query.UUIDFilter
	NamespaceID *query.UUIDFilter
	IsDefault   *bool
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready projects only.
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

// OrderField is a field the project search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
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

// ScopeKind is the kind of a scope of a project search.
type ScopeKind int

// The scope kinds a project search takes.
const (
	ScopeDomain ScopeKind = iota
	ScopeUser
	ScopeResourceGroup
	ScopeNamespace
)

// Scope is a domain, a user, a resource group or a container registry namespace the scoped
// search of projects is limited to.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// DomainScope is the scope of a domain: the projects of the domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: ScopeDomain, ID: id.Runtime()} }

// UserScope is the scope of a user: the projects the user is a member of.
func UserScope(id entity.UserID) Scope { return Scope{Kind: ScopeUser, ID: id.Runtime()} }

// ResourceGroupScope is the scope of a resource group: the projects that may use it.
func ResourceGroupScope(id entity.ResourceGroupID) Scope {
	return Scope{Kind: ScopeResourceGroup, ID: id.Runtime()}
}

// NamespaceScope is the scope of a container registry namespace: the projects related to it.
func NamespaceScope(id entity.ContainerRegistryNamespaceID) Scope {
	return Scope{Kind: ScopeNamespace, ID: id.Runtime()}
}

// CursorInput is the input of the cursor search of projects.
type CursorInput struct {
	Filter Filter
	First  *int
	After  *string
}

// CursorAfter returns After.
func (in CursorInput) CursorAfter() *string { return in.After }

// CursorItem is a project of a cursor page with the cursor of its position.
type CursorItem struct {
	Cursor  string
	Project Project
}

// CursorPage is one page of the cursor search of projects.
type CursorPage struct {
	Items   []CursorItem
	HasNext bool
}

// GroupField is a field the project aggregate groups by.
type GroupField int

// The group fields. CreatedAt is a time group that takes an interval and a time zone.
const (
	GroupDomain GroupField = iota
	GroupType
	GroupState
	GroupCreatedAt
)

// IsTime reports whether the group field is cut into time buckets.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt }

// AggregatePart is the part of a group an aggregate orders by: the key of a group field or
// the number of projects of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartDomain AggregatePart = iota
	PartType
	PartState
	PartCreatedAt
	PartCount
)

// AggregateInput is the input of the global aggregate. A filter with no state condition
// covers the ready projects only, as the search does.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	Limit   *int
}
