package sessionprofile

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And, Or
// and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	ContainerUID *query.IntFilter
	UseSudo      *bool
	CreatedAt    *query.TimeFilter
	Labels       *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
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

// Scope names the users, the projects and the domains whose profiles a scoped search reads.
// The scopes are ORed. At least one list has a value.
type Scope struct {
	UserIDs    []uuid.UUID
	ProjectIDs []uuid.UUID
	DomainIDs  []uuid.UUID
}

// Validate checks the scope: at least one id, and at most MaxScopeIDs of each list.
func (s Scope) Validate() error {
	if len(s.UserIDs)+len(s.ProjectIDs)+len(s.DomainIDs) == 0 {
		return invalid(errcode.Search, "the scope needs at least one user, project or domain")
	}
	for _, l := range [][]uuid.UUID{s.UserIDs, s.ProjectIDs, s.DomainIDs} {
		if len(l) > MaxScopeIDs {
			return invalid(errcode.Search, fmt.Sprintf("a scope list has %d ids, over the limit %d", len(l), MaxScopeIDs))
		}
	}
	return nil
}

// MaxScopeIDs is the number of ids of one scope list.
const MaxScopeIDs = 100

// ScopedSearchInput is the input of the scoped search.
type ScopedSearchInput struct {
	Scope Scope
	SearchInput
}

// AggregateInput is the input of the global aggregate: the total only. The filter is that of
// the search.
type AggregateInput struct {
	Filter Filter
}
