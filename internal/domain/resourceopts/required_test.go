package resourceopts

import (
	"strings"
	"testing"
)

func TestRequiredSlotRefusal(t *testing.T) {
	required := []string{"cpu", "mem", "cuda.mem"}
	refusal := func(devices int32, slots ...Slot) string {
		return RequiredSlotRefusal(required, slots, devices)
	}
	for _, q := range []string{"0", "0.0", "0.000000", "-0", "0e3", "0e-3", "0.0000004", "4e-7", "1e-30"} {
		if why := refusal(0, Slot{"cpu", q}); !strings.Contains(why, "cpu") {
			t.Errorf("cpu %q = %q, want a refusal that names cpu", q, why)
		}
	}
	for _, q := range []string{"1", "0.5", "0.000001", "0.0000005", "5e-7", "1e3", "none", "-1"} {
		if why := refusal(0, Slot{"mem", q}); why != "" {
			t.Errorf("mem %q = %q, want none", q, why)
		}
	}
	if why := refusal(0, Slot{"tpu", "0"}); why != "" {
		t.Errorf("a slot that is not required = %q, want none", why)
	}

	mem := Slot{"cuda.mem", "0"}
	for name, why := range map[string]string{
		"alone":        refusal(0, mem),
		"with 0 asked": refusal(0, mem, Slot{"cuda.device", "0"}, Slot{"cuda.shares", "0"}),
	} {
		if !strings.Contains(why, "cuda.mem") {
			t.Errorf("cuda.mem 0 %s = %q, want a refusal that names cuda.mem", name, why)
		}
	}
	for name, why := range map[string]string{
		"devices":     refusal(1, mem),
		"cuda.device": refusal(0, mem, Slot{"cuda.device", "1"}),
		"cuda.shares": refusal(0, Slot{"cuda.shares", "0.5"}, mem),
	} {
		if why != "" {
			t.Errorf("cuda.mem 0 beside %s = %q, want none", name, why)
		}
	}
	if why := refusal(1, Slot{"cpu", "0"}); !strings.Contains(why, "cpu") {
		t.Errorf("cpu 0 of a GPU request = %q, want a refusal that names cpu", why)
	}
}
