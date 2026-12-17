package sessiontemplate

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the session template search. The conditions that are set apply
// together, and And, Or and Not nest filters. A search with no State condition returns the
// ready templates only.
type Filter struct {
	EntityID    *query.UUIDFilter
	Name        *query.StringFilter
	SessionType *query.StringFilter
	ProjectID   *query.UUIDFilter
	UserID      *query.UUIDFilter
	State       *query.EnumFilter[lifecycle.State]
	CreatedAt   *query.TimeFilter
	UpdatedAt   *query.TimeFilter

	// Labels and KernelGroups are the conditions on the labels and the kernel groups of the
	// template.
	Labels       *query.EntityLabelRelationFilter
	KernelGroups *query.Relation[KernelGroupFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// KernelGroupFilter is the condition on a kernel group of a template. The conditions that are
// set apply together.
type KernelGroupFilter struct {
	FieldID *query.UUIDFilter
	Role    *query.StringFilter
}

// OrderField is a field the search sorts by.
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
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopeKind is the kind of a scope of a session template search.
type ScopeKind int

// The scope kinds a session template search takes.
const (
	ScopeDomain ScopeKind = iota
	ScopeProject
	ScopeUser
)

// Scope is a domain, a project or a user the search is limited to.
type Scope struct {
	Kind ScopeKind
	ID   entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// DomainScope returns the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: ScopeDomain, ID: id.Runtime()} }

// ProjectScope returns the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: ScopeProject, ID: id.Runtime()} }

// UserScope returns the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{Kind: ScopeUser, ID: id.Runtime()} }
