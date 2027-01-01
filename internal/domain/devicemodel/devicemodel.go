package devicemodel

import (
	"fmt"
	"time"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the largest number of device models of a bulk operation.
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

// UpdateInput is the change of a device model. A nil or omitted field stays as it is, and a
// null Vendor or Generation clears it. The memory does not change.
type UpdateInput struct {
	DisplayName *string
	Vendor      patch.Value[string]
	Generation  patch.Value[string]
}

// Validate rejects an empty string.
func (in UpdateInput) Validate() error {
	vendor, hasVendor := in.Vendor.Get()
	generation, hasGeneration := in.Generation.Get()
	if (in.DisplayName != nil && *in.DisplayName == "") || (hasVendor && vendor == "") || (hasGeneration && generation == "") {
		return invalid(errcode.Update, "a field of a device model is not empty")
	}
	return nil
}

// IsEmpty reports an input that changes no field.
func (in UpdateInput) IsEmpty() bool {
	return in.DisplayName == nil && in.Vendor.IsOmitted() && in.Generation.IsOmitted()
}

// UpdateItem is one device model of a partial bulk update.
type UpdateItem struct {
	ID    devicemodelentity.DeviceModelID
	Input UpdateInput
}

// ItemID returns ID.
func (i UpdateItem) ItemID() devicemodelentity.DeviceModelID { return i.ID }

// ItemInput returns Input.
func (i UpdateItem) ItemInput() UpdateInput { return i.Input }

// MergeInput merges the device model SourceID into TargetID.
type MergeInput struct {
	TargetID devicemodelentity.DeviceModelID
	SourceID devicemodelentity.DeviceModelID
}

// Validate rejects a device model merged into itself.
func (in MergeInput) Validate() error {
	if in.TargetID == in.SourceID {
		return invalid(errcode.Update, "a device model is not merged into itself")
	}
	return nil
}

// CheckMergeable rejects device models of different memory.
func CheckMergeable(target, source DeviceModel) error {
	if target.Memory != source.Memory {
		return invalid(errcode.Update, "device models of different memory are not merged")
	}
	return nil
}

// MergeBlocked is the error of a merge while a kernel or a replica waits for the allocation of
// its GPU.
func MergeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
		WithMsg("a kernel or a replica waits for the allocation of a GPU of one of the device models")
}

// PurgeBlocked is the error of a purge of a device model that is referred to.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a device of a node, a kernel, a kernel group, a revision or a deployment group component refers to the device model")
}

// ValidateBulkIDs checks the ids of a bulk operation: at least one, at most MaxBulkItems, and each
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
