package resourcepreset_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
)

func TestCreateInput(t *testing.T) {
	neg := int64(-1)
	cases := map[string]struct {
		in resourcepreset.CreateInput
		ok bool
	}{
		"valid":          {resourcepreset.CreateInput{Name: "small", ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "2"}, {Name: "mem", Quantity: "1.5"}}}, true},
		"no slot":        {resourcepreset.CreateInput{Name: "empty", ResourceSlots: []resourcepreset.Slot{}}, true},
		"empty name":     {resourcepreset.CreateInput{Name: "", ResourceSlots: nil}, false},
		"long name":      {resourcepreset.CreateInput{Name: strings.Repeat("a", resourcepreset.MaxNameLength+1)}, false},
		"negative slot":  {resourcepreset.CreateInput{Name: "p", ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "-1"}}}, false},
		"not a number":   {resourcepreset.CreateInput{Name: "p", ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "two"}}}, false},
		"too many scale": {resourcepreset.CreateInput{Name: "p", ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "0.1234567"}}}, false},
		"repeated slot":  {resourcepreset.CreateInput{Name: "p", ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "1"}, {Name: "cpu", Quantity: "2"}}}, false},
		"blank slot":     {resourcepreset.CreateInput{Name: "p", ResourceSlots: []resourcepreset.Slot{{Name: "", Quantity: "1"}}}, false},
		"negative shmem": {resourcepreset.CreateInput{Name: "p", SharedMemory: &neg}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := c.in.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok = %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("err = %v, want InvalidInput", err)
			}
		})
	}
}

func TestUpdateInput(t *testing.T) {
	if !(resourcepreset.UpdateInput{}).IsEmpty() {
		t.Fatal("an input with no field is not empty")
	}
	name := "next"
	if (resourcepreset.UpdateInput{Name: &name}).IsEmpty() {
		t.Fatal("an input with a name is empty")
	}
	bad := resourcepreset.UpdateInput{ResourceSlots: patch.Set([]resourcepreset.Slot{{Name: "cpu", Quantity: "-1"}})}
	if err := bad.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a negative slot = %v, want InvalidInput", err)
	}
}
