package permission

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter selects permissions. The conditions that are set apply together.
type Filter struct {
	FieldID    *query.UUIDFilter
	RoleID     *query.UUIDFilter
	EntityType *query.StringFilter
	Bit        *query.EnumFilter[int]
	AllFields  *bool
	CreatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a property a search sorts by.
type OrderField int

// The order fields.
const OrderCreatedAt OrderField = iota

// SearchInput is the input of a search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns the page of the search.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// Scope is a role whose permissions a scoped search reads.
type Scope struct{ ID entity.RuntimeID }

// Runtime returns the scope as the gate takes it.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }
