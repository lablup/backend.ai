package credential

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID     *query.UUIDFilter
	Name         *query.StringFilter
	Type         *query.StringFilter
	State        *query.EnumFilter[lifecycle.State]
	DesiredState *query.EnumFilter[lifecycle.DesiredState]
	CreatedAt    *query.TimeFilter
	UpdatedAt    *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// HasState reports whether the filter or a filter nested in it names State. A search with no
// such condition returns the ready credentials only.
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
)

// SearchInput is the input of the scoped search and of the lists under a parent.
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

// RegistryListInput is the input of the list of the credentials under several servers.
type RegistryListInput struct {
	Registries []entity.ContainerRegistryID
	SearchInput
}

// RegistryList is the page of the credentials under one server.
type RegistryList struct {
	RegistryID entity.ContainerRegistryID
	Page       query.Result[Credential]
}
