package recipe

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the recipe searches. The conditions that are set apply together,
// and And, Or and Not nest filters. A search with no State condition returns the ready recipes
// only.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Kind      *query.EnumFilter[Kind]
	ScopeType *query.EnumFilter[ScopeType]
	ProjectID *query.UUIDFilter
	UserID    *query.UUIDFilter
	State     *query.EnumFilter[lifecycle.State]
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Labels is the condition on the labels of the recipe.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of a recipe search.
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

// SearchScope is a project or a user a scoped search is limited to.
type SearchScope struct{ ID entity.RuntimeID }

// Runtime returns the entity id of the scope.
func (s SearchScope) Runtime() entity.RuntimeID { return s.ID }

// ProjectSearchScope returns the scope of a project.
func ProjectSearchScope(id entity.ProjectID) SearchScope { return SearchScope{ID: id.Runtime()} }

// UserSearchScope returns the scope of a user.
func UserSearchScope(id entity.UserID) SearchScope { return SearchScope{ID: id.Runtime()} }
