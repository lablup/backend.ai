package ingress

import "github.com/lablup/backend.ai/internal/domain/query"

// Filter is the filter of an ingress search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	IngressGroupID         *query.UUIDFilter
	ExecutionEnvironmentID *query.UUIDFilter
	// GatewayName matches no name for an ingress without a Gateway.
	GatewayName *query.StringFilter
	CreatedAt   *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field an ingress search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
)

// SearchInput is the input of an ingress search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys. Nil is the default order, created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
