package usagebucket

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxScopes is the number of resource groups a scoped search names at most.
const MaxScopes = 100

// Filter is the filter of the searches and the aggregate. The conditions that are set apply
// together, and And, Or and Not nest filters. ProjectID is for the buckets of a project and
// a user, UserID for the buckets of a user; the other kinds reject them.
type Filter struct {
	ID              *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	DomainID        *query.UUIDFilter
	ProjectID       *query.UUIDFilter
	UserID          *query.UUIDFilter
	// PeriodStart and PeriodEnd match the date column; a time is a date at midnight UTC.
	PeriodStart *query.TimeFilter
	PeriodEnd   *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field a search orders by.
type OrderField int

// The order fields.
const (
	OrderPeriodStart OrderField = iota
	OrderCreatedAt
)

// SearchInput is the input of the offset searches. No order is period_start descending.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	// Skip leaves out the count or the rows the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// DefaultOrder is the order of a search that gives none.
func DefaultOrder() []query.Order[OrderField] {
	return []query.Order[OrderField]{{Field: OrderPeriodStart, Direction: query.Desc}}
}

// ValidateScopes checks that a scoped search names 1 to MaxScopes resource groups, each once.
func ValidateScopes(k Kind, scopes []entity.ResourceGroupID) error {
	if len(scopes) == 0 || len(scopes) > MaxScopes {
		return errcode.NewEntity(k.Type(), errcode.Search, errcode.InvalidInput).WithMsg("a scoped search names 1 to 100 resource groups")
	}
	seen := make(map[entity.ResourceGroupID]struct{}, len(scopes))
	for _, s := range scopes {
		if _, dup := seen[s]; dup {
			return errcode.NewEntity(k.Type(), errcode.Search, errcode.InvalidInput).WithMsg("a resource group is named twice")
		}
		seen[s] = struct{}{}
	}
	return nil
}
