package schedulingprofile_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
)

func str(s string) *string { return &s }

func TestCreateInputChecksTheKinds(t *testing.T) {
	kinds, err := schedulingprofile.NewKinds()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   schedulingprofile.CreateInput
		ok   bool
	}{
		{"defaults", schedulingprofile.CreateInput{Name: "p"}, true},
		{"registered scheduler", schedulingprofile.CreateInput{Name: "p", Changes: schedulingprofile.Changes{Scheduler: str("drf")}}, true},
		{"unregistered scheduler", schedulingprofile.CreateInput{Name: "p", Changes: schedulingprofile.Changes{Scheduler: str("nope")}}, false},
		{"unregistered agent selector", schedulingprofile.CreateInput{Name: "p", Changes: schedulingprofile.Changes{AgentSelector: str("nope")}}, false},
		{"empty name", schedulingprofile.CreateInput{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.in.Validate(kinds)
			if c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if err != nil {
				if k, _ := errcode.KindOf(err); k != errcode.InvalidInput {
					t.Errorf("kind = %v, want InvalidInput", k)
				}
			}
		})
	}
}

func TestReplaceWeightsRejectsADuplicateSlot(t *testing.T) {
	in := schedulingprofile.ReplaceWeightsInput{Weights: []schedulingprofile.Weight{{SlotName: "cpu", Weight: "1"}, {SlotName: "cpu", Weight: "2"}}}
	if err := in.Validate(); err == nil {
		t.Error("a slot twice is invalid")
	}
	in.Weights[1].SlotName = "mem"
	if err := in.Validate(); err != nil {
		t.Errorf("Validate() = %v", err)
	}
}

func TestUpdateInputIsEmpty(t *testing.T) {
	if !(schedulingprofile.UpdateInput{}).IsEmpty() {
		t.Error("an input with no field is empty")
	}
	if (schedulingprofile.UpdateInput{Name: str("x")}).IsEmpty() {
		t.Error("a name is a change")
	}
}
