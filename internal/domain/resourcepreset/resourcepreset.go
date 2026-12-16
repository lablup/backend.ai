package resourcepreset

import (
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The limits of the columns of `resource_presets`, of the slots of a preset and of a partial
// bulk operation. The decimals are the size of numeric(24,6).
const (
	MaxNameLength     = 256
	MaxSlotNameLength = 64
	MaxSlots          = 64
	MaxBulkItems      = 100

	maxDecimalDigits = 18
	maxDecimalScale  = 6
)

// Slot is the quantity of one resource slot. Quantity is a non-negative decimal in the text
// form of PostgreSQL numeric.
type Slot struct {
	Name     string
	Quantity string
}

// ResourcePreset is a resource preset as the layers exchange it. ResourceGroupID is nil for a
// preset of no resource group, which every user reads.
type ResourcePreset struct {
	ID              entity.ResourcePresetID
	Name            string
	ResourceSlots   []Slot
	SharedMemory    *int64
	ResourceGroupID *entity.ResourceGroupID
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Type is the entity type of a resource preset.
func Type() entity.Type { return entity.ResourcePresetKind{}.Type() }

// CreateInput is the input of a create. A nil ResourceGroupID makes a preset of no resource
// group, which needs the global CREATE; a resource group needs the CREATE in the group.
type CreateInput struct {
	ResourceGroupID *entity.ResourceGroupID
	Name            string
	ResourceSlots   []Slot
	SharedMemory    *int64
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := checkSlots(errcode.Create, in.ResourceSlots); err != nil {
		return err
	}
	return checkSharedMemory(errcode.Create, in.SharedMemory)
}

// UpdateInput is the input of an update. A field left out stays; the slots replace the slots of
// the preset as a whole, and a shared memory sent as null is cleared.
type UpdateInput struct {
	Name          *string
	ResourceSlots patch.Value[[]Slot]
	SharedMemory  patch.Value[int64]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.ResourceSlots.IsOmitted() && in.SharedMemory.IsOmitted()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := checkName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if in.ResourceSlots.IsNull() {
		return invalid(errcode.Update, "resource slots cannot be null")
	}
	if slots, ok := in.ResourceSlots.Get(); ok {
		if err := checkSlots(errcode.Update, slots); err != nil {
			return err
		}
	}
	if v, ok := in.SharedMemory.Get(); ok {
		return checkSharedMemory(errcode.Update, &v)
	}
	return nil
}

// UpdateItem is one resource preset of a partial bulk update.
type UpdateItem struct {
	ID    entity.ResourcePresetID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ResourcePresetID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// MoveInput is the input of the move of a preset to another resource group. A nil
// ResourceGroupID makes it a preset of no resource group.
type MoveInput struct {
	ID              entity.ResourcePresetID
	ResourceGroupID *entity.ResourceGroupID
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkSharedMemory(op errcode.Operation, v *int64) error {
	if v != nil && *v < 0 {
		return invalid(op, "shared memory is negative")
	}
	return nil
}

// checkSlots checks the slots of a preset: a slot at most once, with a name and a non-negative
// decimal quantity.
func checkSlots(op errcode.Operation, slots []Slot) error {
	if len(slots) > MaxSlots {
		return invalid(op, fmt.Sprintf("%d resource slots are given, over the limit %d", len(slots), MaxSlots))
	}
	seen := make(map[string]struct{}, len(slots))
	for _, s := range slots {
		if n := utf8.RuneCountInString(s.Name); n < 1 || n > MaxSlotNameLength {
			return invalid(op, fmt.Sprintf("a slot name has %d characters, outside 1 to %d", n, MaxSlotNameLength))
		}
		if _, ok := seen[s.Name]; ok {
			return invalid(op, fmt.Sprintf("the resource slot %q is given twice", s.Name))
		}
		seen[s.Name] = struct{}{}
		if !validQuantity(s.Quantity) {
			return invalid(op, fmt.Sprintf("the quantity of %q is not a non-negative decimal number of at most %d digits and %d decimals", s.Name, maxDecimalDigits, maxDecimalScale))
		}
	}
	return nil
}

// validQuantity reports whether s is a non-negative decimal number with at most 18 digits
// before the point and 6 after, the size of numeric(24,6).
func validQuantity(s string) bool {
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" || len(whole) > maxDecimalDigits || len(frac) > maxDecimalScale || (hasFrac && frac == "") {
		return false
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	_, ok := new(big.Rat).SetString(s)
	return ok
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each resource preset once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ResourcePresetID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no resource preset is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d resource presets are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ResourcePresetID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("resource preset %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// UnknownSlot is the error of a slot name that no resource slot type has.
func UnknownSlot(op errcode.Operation, name string) error {
	return invalid(op, fmt.Sprintf("%q is not a resource slot type", name))
}
