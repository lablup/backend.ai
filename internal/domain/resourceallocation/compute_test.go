package resourceallocation_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

func q(s string) *string { return &s }

func TestRemaining(t *testing.T) {
	got := resourceallocation.Remaining(
		[]resourceallocation.Limit{{SlotName: "cpu", Quantity: q("8")}, {SlotName: "mem", Quantity: q("4.5")}, {SlotName: "gpu"}, {SlotName: "disk", Quantity: q("1")}},
		[]resourceallocation.SlotQuantity{{SlotName: "cpu", Quantity: "3"}, {SlotName: "mem", Quantity: "1.25"}, {SlotName: "gpu", Quantity: "2"}, {SlotName: "disk", Quantity: "5"}},
	)
	want := []*string{q("5"), q("3.25"), nil, q("0")}
	for i, l := range got {
		if (l.Quantity == nil) != (want[i] == nil) || l.Quantity != nil && *l.Quantity != *want[i] {
			t.Errorf("Remaining[%d] = %v, want %v", i, l.Quantity, want[i])
		}
	}
}

func TestSmallest(t *testing.T) {
	got := resourceallocation.Smallest(
		[]resourceallocation.Limit{{SlotName: "cpu", Quantity: q("8")}, {SlotName: "gpu"}},
		[]resourceallocation.Limit{{SlotName: "cpu", Quantity: q("4")}, {SlotName: "gpu", Quantity: q("2")}},
		[]resourceallocation.Limit{{SlotName: "cpu"}, {SlotName: "gpu", Quantity: q("3")}},
	)
	if len(got) != 2 || got[0].Quantity == nil || *got[0].Quantity != "4" || got[1].Quantity == nil || *got[1].Quantity != "2" {
		t.Fatalf("Smallest = %+v, want cpu 4 and gpu 2", got)
	}
	unbounded := resourceallocation.Smallest([]resourceallocation.Limit{{SlotName: "cpu"}}, []resourceallocation.Limit{{SlotName: "cpu"}})
	if unbounded[0].Quantity != nil {
		t.Fatalf("Smallest of unlimited slots = %+v, want unlimited", unbounded)
	}
}

func TestFits(t *testing.T) {
	limits := []resourceallocation.Limit{{SlotName: "cpu", Quantity: q("4")}, {SlotName: "mem"}}
	node := []resourceallocation.SlotQuantity{{SlotName: "cpu", Quantity: "8"}, {SlotName: "mem", Quantity: "16"}}
	for name, tc := range map[string]struct {
		slots []resourceallocation.SlotQuantity
		node  bool
		want  bool
	}{
		"within both":      {[]resourceallocation.SlotQuantity{{SlotName: "cpu", Quantity: "4"}, {SlotName: "mem", Quantity: "16"}}, true, true},
		"over the limit":   {[]resourceallocation.SlotQuantity{{SlotName: "cpu", Quantity: "5"}}, true, false},
		"over the node":    {[]resourceallocation.SlotQuantity{{SlotName: "mem", Quantity: "17"}}, true, false},
		"inactive slot":    {[]resourceallocation.SlotQuantity{{SlotName: "gpu", Quantity: "1"}}, true, true},
		"node not checked": {[]resourceallocation.SlotQuantity{{SlotName: "mem", Quantity: "17"}}, false, true},
		"unlisted ignored": {[]resourceallocation.SlotQuantity{{SlotName: "gpu", Quantity: "1"}}, false, true},
	} {
		if got := resourceallocation.Fits(tc.slots, limits, node, tc.node); got != tc.want {
			t.Errorf("%s: Fits = %v, want %v", name, got, tc.want)
		}
	}
}

func TestFitsNeedsAnAgentForAnActiveSlot(t *testing.T) {
	limits := []resourceallocation.Limit{{SlotName: "cpu"}, {SlotName: "mem"}}
	node := []resourceallocation.SlotQuantity{{SlotName: "cpu", Quantity: "8"}}
	if resourceallocation.Fits([]resourceallocation.SlotQuantity{{SlotName: "mem", Quantity: "1"}}, limits, node, true) {
		t.Error("a slot no agent has fits")
	}
}

func TestAggregateScopeValidate(t *testing.T) {
	if err := (resourceallocation.AggregateScope{}).Validate(); err == nil {
		t.Error("an empty scope is valid")
	}
}
