package modelcard_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/modelcard"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func valid() modelcard.CreateInput {
	return modelcard.CreateInput{Name: "card", Requirements: []modelcard.Requirement{{SlotName: "cpu", MinQuantity: "2"}}}
}

func TestCreateInputChecks(t *testing.T) {
	long := strings.Repeat("a", 300)
	bad := modelcard.AccessLevel("secret")
	for name, mutate := range map[string]func(*modelcard.CreateInput){
		"an empty name":            func(in *modelcard.CreateInput) { in.Name = "" },
		"a long author":            func(in *modelcard.CreateInput) { in.Author = &long },
		"an access level":          func(in *modelcard.CreateInput) { in.AccessLevel = &bad },
		"a negative minimum":       func(in *modelcard.CreateInput) { in.Requirements[0].MinQuantity = "-1" },
		"a minimum of text":        func(in *modelcard.CreateInput) { in.Requirements[0].MinQuantity = "lots" },
		"a slot named twice":       func(in *modelcard.CreateInput) { in.Requirements = append(in.Requirements, in.Requirements[0]) },
		"an empty slot name":       func(in *modelcard.CreateInput) { in.Requirements[0].SlotName = "" },
		"too many fraction digits": func(in *modelcard.CreateInput) { in.Requirements[0].MinQuantity = "0.1234567" },
	} {
		t.Run(name, func(t *testing.T) {
			in := valid()
			mutate(&in)
			if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("Validate = %v, want InvalidInput", err)
			}
		})
	}
	in := valid()
	in.Requirements[0].MinQuantity = "0"
	if err := in.Validate(); err != nil {
		t.Fatalf("a minimum of 0 = %v, want ok", err)
	}
}

func TestUpdateInput(t *testing.T) {
	if !(modelcard.UpdateInput{}).IsEmpty() {
		t.Error("the zero input changes a field")
	}
	if (modelcard.UpdateInput{Requirements: []modelcard.Requirement{}}).IsEmpty() {
		t.Error("an empty list of requirements clears them")
	}
	empty := ""
	if err := (modelcard.UpdateInput{Name: &empty}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty name = %v", err)
	}
	if err := (modelcard.UpdateInput{Title: patch.Null[string]()}).Validate(); err != nil {
		t.Errorf("a null title = %v", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.ModelCardKind](uuid.Must(uuid.NewV7()))
	if err := modelcard.ValidateBulkIDs(errcode.Purge, []entity.ModelCardID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a repeated id = %v", err)
	}
	if err := modelcard.ValidateBulkIDs(errcode.Purge, []entity.ModelCardID{id}); err != nil {
		t.Errorf("one id = %v", err)
	}
}
