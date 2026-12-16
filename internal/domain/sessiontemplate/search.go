package sessiontemplate

import (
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
