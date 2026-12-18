package artifactstorage

import (
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	Name             *query.StringFilter
	Type             *query.StringFilter
	StorageProxyName *query.StringFilter
	CredentialID     *query.UUIDFilter
	IsDefault        *bool
	// Settings are equality conditions on the query keys of the entity extensions.
	Settings  []entityext.KeyValue
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Namespaces and Labels are the conditions on the namespaces and the labels of the storage.
	Namespaces *NamespaceRelationFilter
	Labels     *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// NamespaceFilter is the condition on the namespaces of a storage. At least one condition is
// set.
type NamespaceFilter struct {
	EntityID          *query.UUIDFilter
	ArtifactStorageID *query.UUIDFilter
	Namespace         *query.StringFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f NamespaceFilter) IsEmpty() bool {
	return f.EntityID == nil && f.ArtifactStorageID == nil && (f.Namespace == nil || f.Namespace.IsEmpty()) && f.CreatedAt == nil && f.UpdatedAt == nil
}

// NamespaceRelationFilter is the condition of the search of a storage on its namespaces.
// Some, Every and None take a filter that holds at least one condition. Every holds for a
// storage with no namespace. Exists true matches a storage with a namespace and false one with
// none.
type NamespaceRelationFilter struct {
	Some   *NamespaceFilter
	Every  *NamespaceFilter
	None   *NamespaceFilter
	Exists *bool
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderType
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

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupType GroupField = iota
	GroupCreatedAt
	GroupUpdatedAt
)

// IsTime reports whether the field is a time and takes an interval and a time zone.
func (f GroupField) IsTime() bool { return f == GroupCreatedAt || f == GroupUpdatedAt }

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartType AggregatePart = iota
	PartCreatedAt
	PartUpdatedAt
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []query.Group[GroupField]
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}
