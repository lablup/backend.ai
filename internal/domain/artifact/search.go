package artifact

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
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
	// Labels is the condition on the labels of the artifact.
	Labels *query.EntityLabelRelationFilter
	// Registry is the condition on the registry of the artifact, Revisions on its revisions.
	Registry  *query.Relation[RegistryFilter]
	Revisions *query.Relation[RevisionFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// RegistryFilter is the condition on the registry of an artifact. The conditions that are set
// apply together.
type RegistryFilter struct {
	EntityID *query.UUIDFilter
	Name     *query.StringFilter
	Type     *query.StringFilter
	URL      *query.StringFilter
	// Settings are equality conditions on the query keys of the entity extensions.
	Settings     []entityext.KeyValue
	CredentialID *query.UUIDFilter
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter
}

// RevisionFilter is the condition on a revision of an artifact. The conditions that are set
// apply together.
type RevisionFilter struct {
	FieldID            *query.UUIDFilter
	ArtifactID         *query.UUIDFilter
	Version            *query.StringFilter
	SizeBytes          *query.IntFilter
	DesiredState       *query.EnumFilter[string]
	State              *query.EnumFilter[string]
	RemoteState        *query.EnumFilter[string]
	StorageNamespaceID *query.UUIDFilter
	TargetVFolderID    *query.UUIDFilter
	CreatedAt          *query.TimeFilter
	UpdatedAt          *query.TimeFilter
	SourceUpdatedAt    *query.TimeFilter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready artifacts only.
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
	OrderType
	OrderScannedAt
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

// RegistryListInput is the input of the list of the artifacts under each of several
// registries.
type RegistryListInput struct {
	Registries []entity.ArtifactRegistryID
	Filter     Filter
	Order      []query.Order[OrderField]
	Page       query.Page
	Skip       query.Skip
}

// RegistryList is the page of the artifacts of one registry.
type RegistryList struct {
	RegistryID entity.ArtifactRegistryID
	Page       query.Result[Artifact]
}

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupType GroupField = iota
	GroupState
	GroupRegistryID
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartType AggregatePart = iota
	PartState
	PartRegistryID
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
