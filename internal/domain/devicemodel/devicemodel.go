package devicemodel

import (
	"fmt"
	"time"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the largest number of ids of a bulk get.
const MaxBulkItems = 100

// DeviceModel is a kind of device as the layers exchange it.
type DeviceModel struct {
	ID devicemodelentity.DeviceModelID
	// Vendor is nil when no driver reported it.
	Vendor      *string
	DisplayName string
	// Generation is nil when it is not known.
	Generation *string
	// Memory is the memory of one device in bytes, as decimal text.
	Memory    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the entity type of a device model.
func Type() entity.Type { return devicemodelentity.Kind{}.Type() }

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID    *query.UUIDFilter
	DisplayName *query.StringFilter
	Vendor      *query.StringFilter
	Generation  *query.StringFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderDisplayName
	OrderUpdatedAt
)

// SearchInput is the input of the global and the public search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, and each
// device model once.
func ValidateBulkIDs(op errcode.Operation, ids []devicemodelentity.DeviceModelID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no device model is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d device models are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[devicemodelentity.DeviceModelID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("device model %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
