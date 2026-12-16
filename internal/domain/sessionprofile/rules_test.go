package sessionprofile_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
)

func TestCreateInputValidate(t *testing.T) {
	neg := -1
	cases := []struct {
		name string
		in   sessionprofile.CreateInput
		ok   bool
	}{
		{"name only", sessionprofile.CreateInput{Name: "p"}, true},
		{"empty name", sessionprofile.CreateInput{}, false},
		{"negative uid", sessionprofile.CreateInput{Name: "p", ContainerUID: &neg}, false},
		{"resources", sessionprofile.CreateInput{Name: "p", Kernel: sessionprofile.KernelInput{Resources: []sessionprofile.Slot{{SlotName: "cpu", Quantity: "2"}}}}, true},
		{"duplicate slot", sessionprofile.CreateInput{Name: "p", Kernel: sessionprofile.KernelInput{Resources: []sessionprofile.Slot{{SlotName: "cpu", Quantity: "2"}, {SlotName: "cpu", Quantity: "1"}}}}, false},
		{"bad quantity", sessionprofile.CreateInput{Name: "p", Kernel: sessionprofile.KernelInput{Resources: []sessionprofile.Slot{{SlotName: "cpu", Quantity: "x"}}}}, false},
		{"environ not an object", sessionprofile.CreateInput{Name: "p", Kernel: sessionprofile.KernelInput{Environ: []byte(`[1]`)}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.in.Validate(); c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

func TestScopeValidate(t *testing.T) {
	if err := (sessionprofile.Scope{}).Validate(); err == nil {
		t.Error("an empty scope is invalid")
	}
}
