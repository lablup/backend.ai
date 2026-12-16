package storagevolume

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	Name             *query.StringFilter
	StorageBackendID *query.UUIDFilter
	StorageGroupID   *query.UUIDFilter
	State            *query.EnumFilter[lifecycle.State]
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter
	DeletedAt        *query.TimeFilter
	Labels           *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready volumes only.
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
	OrderName
	OrderDeletedAt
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

// ListInput is the input of the list under storage backends.
type ListInput struct {
	Backends []entity.StorageBackendID
	Filter   Filter
	Order    []query.Order[OrderField]
	Page     query.Page
	Skip     query.Skip
}

// GroupListInput is the input of the list under storage groups.
type GroupListInput struct {
	Groups []entity.StorageGroupID
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupState GroupField = iota
	GroupStorageBackendID
)

// Group is one group field of an aggregate. WithoutNull leaves the group with a null key out
// of the groups; the total still counts those rows.
type Group struct {
	Field       GroupField
	WithoutNull bool
}

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartState AggregatePart = iota
	PartStorageBackendID
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter Filter
	// GroupBy lists the group fields. Nil is no group: the answer is the total only.
	GroupBy []Group
	// Order lists the order keys of the groups, the first key first.
	Order []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// BackendList is the page of the volumes of one storage backend; it is empty for a backend in
// which the caller may not read volumes.
type BackendList struct {
	BackendID entity.StorageBackendID
	Page      query.Result[Volume]
}

// StorageGroupList is the page of the volumes of one storage group; it is empty for a storage
// group in which the caller may not read volumes.
type StorageGroupList struct {
	StorageGroupID entity.StorageGroupID
	Page           query.Result[Volume]
}
