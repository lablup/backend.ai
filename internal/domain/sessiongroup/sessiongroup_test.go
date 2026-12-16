package sessiongroup_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
)

func TestCreateInputValidate(t *testing.T) {
	ok := sessiongroup.CreateInput{Direction: sessiongroup.DirectionSpread, Enforcement: sessiongroup.EnforcementPreferred}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid input: %v", err)
	}
	for name, in := range map[string]sessiongroup.CreateInput{
		"direction":   {Direction: "sideways", Enforcement: sessiongroup.EnforcementStrict},
		"enforcement": {Direction: sessiongroup.DirectionPack, Enforcement: "maybe"},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestUpdateInputNeedsAField(t *testing.T) {
	if err := (sessiongroup.UpdateInput{}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty update: %v, want invalid input", err)
	}
	d := sessiongroup.DirectionNone
	if err := (sessiongroup.UpdateInput{Direction: &d}).Validate(); err != nil {
		t.Fatalf("a direction: %v", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.SessionGroupKind](uuid.Must(uuid.NewV7()))
	if err := sessiongroup.ValidateBulkIDs(errcode.Purge, []entity.SessionGroupID{id}); err != nil {
		t.Fatalf("one id: %v", err)
	}
	if err := sessiongroup.ValidateBulkIDs(errcode.Purge, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no id: %v", err)
	}
	if err := sessiongroup.ValidateBulkIDs(errcode.Purge, []entity.SessionGroupID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a repeated id: %v", err)
	}
}

func TestPurgeBlockedIsAConflict(t *testing.T) {
	if !errors.Is(sessiongroup.PurgeBlocked(), errcode.Conflict) {
		t.Fatal("PurgeBlocked is not a conflict")
	}
}
