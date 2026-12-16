package deployment

import "github.com/lablup/backend.ai/internal/domain/query"

// Filter is the filter of the deployment search. The conditions that are set apply together,
// and And, Or and Not nest filters.
type Filter struct {
	EntityID        *query.UUIDFilter
	Name            *query.StringFilter
	DomainID        *query.UUIDFilter
	ProjectID       *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	CreatorID       *query.UUIDFilter
	OwnerID         *query.UUIDFilter
	DesiredState    *query.EnumFilter[DesiredState]
	State           *query.EnumFilter[State]
	Strategy        *query.StringFilter
	OpenToPublic    *bool
	URL             *query.StringFilter
	CreatedAt       *query.TimeFilter
	UpdatedAt       *query.TimeFilter
	TerminatedAt    *query.TimeFilter

	Tags                *query.StringFilter
	ReplicaCount        *query.IntFilter
	DesiredReplicaCount *query.IntFilter
	Labels              *query.EntityLabelRelationFilter
	Revisions           *Relation[RevisionFilter]
	Replicas            *Relation[ReplicaFilter]
	Agents              *Relation[AgentFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// Relation is a filter on the rows of a to-many relation: some, every and none match the rows
// with a condition, exists whether there is a row at all.
type Relation[F any] struct {
	Some   *F
	Every  *F
	None   *F
	Exists *bool
}

// OrderField is a field the deployment search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderState
	OrderTerminatedAt
)

// SearchInput is the input of the global search.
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
