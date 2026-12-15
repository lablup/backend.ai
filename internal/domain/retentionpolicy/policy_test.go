package retentionpolicy_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

func intp(n int) *int { return &n }

func TestCreateInputValidate(t *testing.T) {
	if err := (retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogs, RetentionPeriodDays: 1}).Validate(); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]retentionpolicy.CreateInput{
		"category": {Category: "x", RetentionPeriodDays: 1},
		"days":     {Category: retentionpolicy.CategoryLogs, RetentionPeriodDays: 0},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestUpdateInputValidate(t *testing.T) {
	if err := (retentionpolicy.UpdateInput{}).Validate(); err != nil {
		t.Fatal(err)
	}
	if !(retentionpolicy.UpdateInput{}).IsEmpty() || (retentionpolicy.UpdateInput{RetentionPeriodDays: intp(2)}).IsEmpty() {
		t.Fatal("IsEmpty is wrong")
	}
	if err := (retentionpolicy.UpdateInput{RetentionPeriodDays: intp(0)}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("0 days = %v", err)
	}
}

func TestEveryCategoryIsValid(t *testing.T) {
	if got := len(retentionpolicy.Categories()); got != 10 {
		t.Fatalf("%d categories, want 10", got)
	}
	for _, c := range retentionpolicy.Categories() {
		if !c.Valid() {
			t.Errorf("%q is not valid", c)
		}
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.RetentionPolicyKind](uuid.Must(uuid.NewV7()))
	if err := retentionpolicy.ValidateBulkIDs(errcode.Purge, []entity.RetentionPolicyID{a, a}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("duplicate = %v", err)
	}
	if err := retentionpolicy.ValidateBulkIDs(errcode.Purge, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("empty = %v", err)
	}
}
