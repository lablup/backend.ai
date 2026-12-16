package deploymentrevisionpreset

import "github.com/lablup/backend.ai/internal/domain/query"

// Filter is the filter of the preset search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	RuntimeVariantID *query.UUIDFilter
	ImageID          *query.UUIDFilter
	Name             *query.StringFilter
	Description      *query.StringFilter
	Strategy         *query.StringFilter
	ReplicaCount     *query.IntFilter
	OpenToPublic     *bool
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter

	// Labels is the condition on the labels of the preset.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the preset search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderRank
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
