package user

import (
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the user search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	EntityID         *query.UUIDFilter
	Username         *query.StringFilter
	Email            *query.StringFilter
	FullName         *query.StringFilter
	Description      *query.StringFilter
	IntegrationName  *query.StringFilter
	DomainID         *query.UUIDFilter
	ResourcePolicyID *query.UUIDFilter
	StoragePolicyID  *query.UUIDFilter
	StorageProfileID *query.UUIDFilter
	SessionProfileID *query.UUIDFilter
	Role             *query.EnumFilter[Role]
	State            *query.EnumFilter[lifecycle.State]
	DesiredState     *query.EnumFilter[lifecycle.DesiredState]
	IsActive         *bool
	EmailVerified    *bool
	CreatedAt        *query.TimeFilter
	UpdatedAt        *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready users only.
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

// OrderField is a field the user search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderUsername
	OrderEmail
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
