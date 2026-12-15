package entitylabel_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func target() entity.RuntimeID {
	return entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
}

func TestSetInputValidate(t *testing.T) {
	ok := entitylabel.SetInput{Target: target(), Key: "k", Value: "v"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]entitylabel.SetInput{
		"no type":    {Target: entity.RuntimeID{UUID: uuid.Must(uuid.NewV7())}, Key: "k", Value: "v"},
		"empty key":  {Target: target(), Key: "", Value: "v"},
		"long key":   {Target: target(), Key: strings.Repeat("k", 256), Value: "v"},
		"empty val":  {Target: target(), Key: "k", Value: ""},
		"long value": {Target: target(), Key: "k", Value: strings.Repeat("v", 256)},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

func TestValidateBulkSet(t *testing.T) {
	a := target()
	if err := entitylabel.ValidateBulkSet([]entitylabel.SetInput{{Target: a, Key: "k", Value: "1"}, {Target: a, Key: "j", Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	dup := []entitylabel.SetInput{{Target: a, Key: "k", Value: "1"}, {Target: a, Key: "k", Value: "2"}}
	if err := entitylabel.ValidateBulkSet(dup); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a target and key twice = %v", err)
	}
	if err := entitylabel.ValidateBulkSet(nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no item = %v", err)
	}
	many := make([]entitylabel.SetInput, entitylabel.MaxBulkItems+1)
	for i := range many {
		many[i] = entitylabel.SetInput{Target: target(), Key: "k", Value: "v"}
	}
	if err := entitylabel.ValidateBulkSet(many); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("over the limit = %v", err)
	}
}

func TestValidateTargets(t *testing.T) {
	a := target()
	if err := entitylabel.ValidateTargets([]entity.RuntimeID{a}); err != nil {
		t.Fatal(err)
	}
	if err := entitylabel.ValidateTargets([]entity.RuntimeID{a, a}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a target twice = %v", err)
	}
	if err := entitylabel.ValidateTargets(nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no target = %v", err)
	}
}
