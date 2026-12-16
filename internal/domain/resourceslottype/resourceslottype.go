package resourceslottype

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The limits of the columns of `resource_slot_types`, and of a partial bulk operation.
const (
	MaxSlotNameLength    = 64
	MaxDisplayName       = 128
	MaxDescriptionLength = 256
	MaxDisplayUnit       = 32
	MaxDisplayIcon       = 64
	MaxBulkItems         = 100
)

// Kind is how the quantity of a slot is counted, as the database stores it.
type Kind string

// The slot kinds.
const (
	KindCount   Kind = "count"
	KindBytes   Kind = "bytes"
	KindUnique  Kind = "unique"
	KindUnified Kind = "unified"
)

// Valid reports whether k is one of the four kinds.
func (k Kind) Valid() bool {
	switch k {
	case KindCount, KindBytes, KindUnique, KindUnified:
		return true
	}
	return false
}

// ResourceSlotType is a resource slot type as the layers exchange it.
type ResourceSlotType struct {
	ID                      entity.ResourceSlotTypeID
	SlotName                string
	SlotType                Kind
	Required                bool
	Enabled                 bool
	DisplayName             string
	Description             string
	DisplayUnit             string
	DisplayIcon             string
	NumberFormatBinary      bool
	NumberFormatRoundLength int32
	Rank                    int32
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// Type is the entity type of a resource slot type.
func Type() entity.Type { return entity.ResourceSlotTypeKind{}.Type() }

// CreateInput is the input of a create. A nil field takes the default of the column.
type CreateInput struct {
	SlotName                string
	SlotType                Kind
	Required                *bool
	Enabled                 *bool
	DisplayName             *string
	Description             *string
	DisplayUnit             *string
	DisplayIcon             *string
	NumberFormatBinary      *bool
	NumberFormatRoundLength *int
	Rank                    *int
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if n := utf8.RuneCountInString(in.SlotName); n < 1 || n > MaxSlotNameLength {
		return invalid(errcode.Create, fmt.Sprintf("slot name has %d characters, not 1 to %d", n, MaxSlotNameLength))
	}
	if !in.SlotType.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a slot type", string(in.SlotType)))
	}
	return checkDisplay(errcode.Create, display{in.DisplayName, in.Description, in.DisplayUnit, in.DisplayIcon, in.NumberFormatRoundLength, in.Rank})
}

// UpdateInput is the input of an update. A field left out stays; no field is cleared. The
// slot name and the slot type do not change.
type UpdateInput struct {
	Required                *bool
	Enabled                 *bool
	DisplayName             *string
	Description             *string
	DisplayUnit             *string
	DisplayIcon             *string
	NumberFormatBinary      *bool
	NumberFormatRoundLength *int
	Rank                    *int
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in == UpdateInput{}
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	return checkDisplay(errcode.Update, display{in.DisplayName, in.Description, in.DisplayUnit, in.DisplayIcon, in.NumberFormatRoundLength, in.Rank})
}

// UpdateItem is one resource slot type of a partial bulk update.
type UpdateItem struct {
	ID    entity.ResourceSlotTypeID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ResourceSlotTypeID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// display is the fields of a create or an update that have a limit of their own.
type display struct {
	name, description, unit, icon *string
	roundLength, rank             *int
}

func checkDisplay(op errcode.Operation, d display) error {
	for _, f := range []struct {
		name  string
		value *string
		max   int
	}{
		{"display name", d.name, MaxDisplayName}, {"description", d.description, MaxDescriptionLength},
		{"display unit", d.unit, MaxDisplayUnit}, {"display icon", d.icon, MaxDisplayIcon},
	} {
		if f.value == nil {
			continue
		}
		if n := utf8.RuneCountInString(*f.value); n > f.max {
			return invalid(op, fmt.Sprintf("%s has %d characters, over the limit %d", f.name, n, f.max))
		}
	}
	if d.roundLength != nil && (*d.roundLength < 0 || *d.roundLength > math.MaxInt32) {
		return invalid(op, fmt.Sprintf("number format round length %d is outside 0 to %d", *d.roundLength, math.MaxInt32))
	}
	if d.rank != nil && (*d.rank < math.MinInt32 || *d.rank > math.MaxInt32) {
		return invalid(op, fmt.Sprintf("rank %d is outside %d to %d", *d.rank, math.MinInt32, math.MaxInt32))
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each resource slot type once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ResourceSlotTypeID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no resource slot type is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d resource slot types are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ResourceSlotTypeID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("resource slot type %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID    *query.UUIDFilter
	SlotName    *query.StringFilter
	SlotType    *query.EnumFilter[Kind]
	DisplayName *query.StringFilter
	Enabled     *bool
	Required    *bool

	// Labels is the condition on the labels of the resource slot type.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderSlotName
	OrderRank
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

// GroupField is a field the aggregate groups by.
type GroupField int

// The group fields.
const (
	GroupSlotType GroupField = iota
	GroupEnabled
)

// AggregatePart is the part of a group an aggregate orders by.
type AggregatePart int

// The parts an aggregate orders by.
const (
	PartSlotType AggregatePart = iota
	PartEnabled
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

// PurgeBlocked is the conflict of a purge of a resource slot type that agents, sessions, presets,
// policies, deployments, usage records or the other tables that hold slot quantities still name.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a table that holds slot quantities or limits still uses the resource slot type")
}
