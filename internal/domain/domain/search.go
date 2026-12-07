package domain

import (
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the domain search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	Name         *query.StringFilter
	Description  *query.StringFilter
	EntityID     *query.UUIDFilter
	State        []lifecycle.State
	DesiredState []lifecycle.DesiredState
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the domain search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
)

// SearchInput is the input of the admin search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
}
