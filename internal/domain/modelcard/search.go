package modelcard

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the model card search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	ProjectID    *query.UUIDFilter
	VFolderID    *query.UUIDFilter
	CreatorID    *query.UUIDFilter
	Author       *query.StringFilter
	Title        *query.StringFilter
	ModelVersion *query.StringFilter
	Task         *query.StringFilter
	Category     *query.StringFilter
	Architecture *query.StringFilter
	// Framework and Label match a card that has an element that satisfies the filter.
	Framework   *query.StringFilter
	Label       *query.StringFilter
	License     *query.StringFilter
	AccessLevel *query.EnumFilter[AccessLevel]
	CreatedAt   *query.TimeFilter
	UpdatedAt   *query.TimeFilter

	// Labels is the condition on the labels of the model card.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the model card search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of a search.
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

// ScopeKind is the kind of a scope of a model card search.
type ScopeKind int

// The scope kinds a model card search takes.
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
