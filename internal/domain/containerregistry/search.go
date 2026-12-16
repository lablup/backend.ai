package containerregistry

import (
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	RegistryName *query.StringFilter
	URL          *query.StringFilter
	SslVerify    *bool
	Type         *query.StringFilter
	State        *query.EnumFilter[lifecycle.State]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
	// Settings are equality conditions on the query keys of the server types.
	Settings []entityext.KeyValue

	// Namespaces and Labels are the conditions on the namespaces and the labels of the server.
	Namespaces *NamespaceRelationFilter
	Labels     *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// NamespaceFilter is the condition on the namespaces of a server. At least one condition is
// set. A filter with no state condition matches the ready namespaces only.
type NamespaceFilter struct {
	EntityID         *query.UUIDFilter
	RegistryID       *query.UUIDFilter
	Namespace        *query.StringFilter
	HasWebhookSecret *bool
	IsGlobal         *bool
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f NamespaceFilter) IsEmpty() bool {
	return f.EntityID == nil && f.RegistryID == nil && (f.Namespace == nil || f.Namespace.IsEmpty()) &&
		f.HasWebhookSecret == nil && f.IsGlobal == nil && f.State == nil && f.DesiredState == nil &&
		f.CreatedAt == nil && f.UpdatedAt == nil
}

// NamespaceRelationFilter is the condition of the search of a server on its namespaces. Some,
// Every and None take a filter that holds at least one condition. Every holds for a server with
// no namespace. Exists true matches a server with a namespace and false one with none.
type NamespaceRelationFilter struct {
	Some   *NamespaceFilter
	Every  *NamespaceFilter
	None   *NamespaceFilter
	Exists *bool
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready servers only.
func (f Filter) HasState() bool {
	if f.State != nil {
		return true
	}
	for _, list := range [][]Filter{f.And, f.Or, f.Not} {
		for _, n := range list {
			if n.HasState() {
				return true
			}
		}
	}
	return false
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderRegistryName
	OrderURL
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
	GroupState
)

// AggregatePart is the part of a group an aggregate orders by: a key of a group field, or
// the number of servers of a group.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartType AggregatePart = iota
	PartState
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
