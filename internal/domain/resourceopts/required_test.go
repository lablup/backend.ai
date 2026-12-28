package resourceopts

import (
	"strings"
	"testing"
)

func TestRequiredSlotRefusal(t *testing.T) {
	required := []string{"cpu", "mem"}
	for _, q := range []string{"0", "0.0", "0.000000", "-0", "0e3", "0e-3", "0.0000004", "4e-7", "1e-30"} {
		if why := RequiredSlotRefusal(required, "cpu", q); !strings.Contains(why, "cpu") {
			t.Errorf("cpu %q = %q, want a refusal that names cpu", q, why)
		}
	}
	for _, q := range []string{"1", "0.5", "0.000001", "0.0000005", "5e-7", "1e3", "none", "-1"} {
		if why := RequiredSlotRefusal(required, "mem", q); why != "" {
			t.Errorf("mem %q = %q, want none", q, why)
		}
	}
	if why := RequiredSlotRefusal(required, "cuda.mem", "0"); why != "" {
		t.Errorf("a slot that is not required = %q, want none", why)
	}
}
