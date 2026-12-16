package fairshare

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Slot is the amount of one resource slot, in the unit of its slot type.
type Slot struct {
	Name     string
	Quantity query.Decimal
}

// Snapshot is what the worker calculated for a fair share.
type Snapshot struct {
	FairShareFactor query.Decimal
	NormalizedUsage query.Decimal
	// TotalDecayedUsage is the decayed usage of each slot over the lookback, by slot name.
	TotalDecayedUsage []Slot
	// LookbackStart and LookbackEnd are dates at 00:00 UTC; nil until the first calculation.
	LookbackStart *time.Time
	LookbackEnd   *time.Time
	// LastCalculatedAt is nil until the first calculation.
	LastCalculatedAt *time.Time
}

// DefaultSnapshot is the snapshot of a target with no row.
func DefaultSnapshot() Snapshot {
	return Snapshot{FairShareFactor: DefaultFairShareFactor, NormalizedUsage: DefaultNormalizedUsage}
}

// The values of a fair share that has not been calculated, the defaults of its columns.
const (
	DefaultFairShareFactor query.Decimal = "1"
	DefaultNormalizedUsage query.Decimal = "0"
)

// Share is what a domain, a project and a user fair share have in common. A target with no
// row has the defaults: no weight, the effective weight of the scheduling profile of the
// resource group, the default snapshot and no time.
type Share struct {
	ResourceGroupID entity.ResourceGroupID
	// Weight is nil when the row uses the default weight of the scheduling profile.
	Weight *query.Decimal
	// EffectiveWeight is the weight the calculation uses.
	EffectiveWeight query.Decimal
	Snapshot        Snapshot
	// CreatedAt and UpdatedAt are nil for a target with no row.
	CreatedAt *time.Time
	UpdatedAt *time.Time
}

// DomainShare is the fair share of a domain in a resource group.
type DomainShare struct {
	Share
	DomainID entity.DomainID
}

// ProjectShare is the fair share of a project in a resource group. DomainID is the domain of
// the project, which the filter reads; the API does not return it.
type ProjectShare struct {
	Share
	ProjectID entity.ProjectID
	DomainID  entity.DomainID
}

// UserShare is the fair share of a user in a project, in a resource group.
type UserShare struct {
	Share
	UserID    entity.UserID
	ProjectID entity.ProjectID
	// SchedulingRank is the rank the worker gave the user; nil until the first calculation.
	SchedulingRank *int32
}

// DomainKey names a domain fair share by its two ends.
type DomainKey struct {
	ResourceGroupID entity.ResourceGroupID
	DomainID        entity.DomainID
}

// ProjectKey names a project fair share by its two ends.
type ProjectKey struct {
	ResourceGroupID entity.ResourceGroupID
	ProjectID       entity.ProjectID
}

// UserKey names a user fair share by its three ends.
type UserKey struct {
	ResourceGroupID entity.ResourceGroupID
	UserID          entity.UserID
	ProjectID       entity.ProjectID
}

// Filter is the filter of the fair share searches. The conditions that are set apply
// together, and And, Or and Not nest filters. A fair share has the conditions of its target:
// DomainID is the target of a domain fair share and the domain of a project fair share,
// ProjectID the target of a project fair share and the project of a user fair share, and
// UserID the user of a user fair share. A condition on an id the kind has not is invalid
// input.
type Filter struct {
	ResourceGroupID  *query.UUIDFilter
	DomainID         *query.UUIDFilter
	ProjectID        *query.UUIDFilter
	UserID           *query.UUIDFilter
	FairShareFactor  *query.DecimalFilter
	LastCalculatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the fair share searches sort by.
type OrderField int

// The order fields of the fair share searches.
const (
	OrderFairShareFactor OrderField = iota
	OrderCreatedAt
)

// SearchInput is the input of the fair share searches.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
