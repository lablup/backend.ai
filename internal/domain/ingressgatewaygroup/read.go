package ingressgatewaygroup

import "github.com/lablup/backend.ai/internal/domain/query"

// Filter is the filter of an ingress gateway group search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	Name      *query.StringFilter
	Purpose   *query.EnumFilter[Purpose]
	IsDefault *bool
	CreatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field an ingress gateway group search sorts by.
type OrderField int

// The order fields.
const (
	OrderName OrderField = iota
	OrderCreatedAt
)

// SearchInput is the input of an ingress gateway group search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
