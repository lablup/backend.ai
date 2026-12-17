package artifactregistry

import (
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID *query.UUIDFilter
	Name     *query.StringFilter
	Type     *query.StringFilter
	URL      *query.StringFilter
	// Settings are equality conditions on the query keys of the entity extensions.
	Settings     []entityext.KeyValue
	CredentialID *query.UUIDFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
	// Labels is the condition on the labels of the registry.
	Labels *query.EntityLabelRelationFilter
	// Artifacts is the condition on the artifacts of the registry.
	Artifacts *query.Relation[ArtifactFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// ArtifactFilter is the condition on an artifact of a registry. The conditions that are set
// apply together. Each of some, every and none with no condition on State reads the ready
// artifacts only, and exists counts the ready artifacts.
type ArtifactFilter struct {
	EntityID           *query.UUIDFilter
	Type               *query.EnumFilter[string]
	Name               *query.StringFilter
	RegistryID         *query.UUIDFilter
	SourceRegistryType *query.StringFilter
	Readonly           *bool
	State              *query.EnumFilter[lifecycle.State]
	ScannedAt          *query.TimeFilter
	CreatedAt          *query.TimeFilter
	UpdatedAt          *query.TimeFilter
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
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartType AggregatePart = iota
	PartCount
)

// AggregateInput is the input of the global aggregate. The filter is that of the search.
type AggregateInput struct {
	Filter  Filter
	GroupBy []query.Group[GroupField]
	Order   []query.Order[AggregatePart]
	// Limit is the number of groups; nil is query.DefaultLimit.
	Limit *int
}

// TypeInfo describes an entity extension of the artifact registry.
type TypeInfo struct {
	Description     entityext.Description
	CredentialTypes []string
}
