package resourceslottype_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

func ptr[T any](v T) *T { return &v }

func TestCreateInputValidate(t *testing.T) {
	ok := resourceslottype.CreateInput{SlotName: "cuda.device", SlotType: resourceslottype.KindUnique}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid input = %v", err)
	}
	for name, in := range map[string]resourceslottype.CreateInput{
		"an empty name":       {SlotName: "", SlotType: resourceslottype.KindCount},
		"a long name":         {SlotName: strings.Repeat("a", 65), SlotType: resourceslottype.KindCount},
		"an unknown type":     {SlotName: "a", SlotType: "other"},
		"a long unit":         {SlotName: "a", SlotType: resourceslottype.KindCount, DisplayUnit: ptr(strings.Repeat("u", 33))},
		"a negative rounding": {SlotName: "a", SlotType: resourceslottype.KindCount, NumberFormatRoundLength: ptr(-1)},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
}

func TestUpdateInput(t *testing.T) {
	if !(resourceslottype.UpdateInput{}).IsEmpty() {
		t.Error("an empty input is not empty")
	}
	if (resourceslottype.UpdateInput{Enabled: ptr(false)}).IsEmpty() {
		t.Error("an input that sets enabled to false is empty")
	}
	if err := (resourceslottype.UpdateInput{Description: ptr(strings.Repeat("d", 257))}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a long description = %v, want InvalidInput", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.ResourceSlotTypeKind](uuid.Must(uuid.NewV7()))
	b := entity.NewID[entity.ResourceSlotTypeKind](uuid.Must(uuid.NewV7()))
	if err := resourceslottype.ValidateBulkIDs(errcode.Purge, []entity.ResourceSlotTypeID{a, b}); err != nil {
		t.Errorf("two ids = %v", err)
	}
	many := make([]entity.ResourceSlotTypeID, resourceslottype.MaxBulkItems+1)
	for i := range many {
		many[i] = entity.NewID[entity.ResourceSlotTypeKind](uuid.Must(uuid.NewV7()))
	}
	for name, ids := range map[string][]entity.ResourceSlotTypeID{"none": nil, "a repeat": {a, a}, "too many": many} {
		if err := resourceslottype.ValidateBulkIDs(errcode.Purge, ids); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
}
