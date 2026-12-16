package resourcepolicy_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

func ptr[T any](v T) *T { return &v }

func TestCreateInputValidate(t *testing.T) {
	ok := resourcepolicy.CreateInput{
		Name:               "default",
		TotalResourceSlots: []resourcepolicy.Limit{{SlotName: "cpu", Quantity: ptr("8")}, {SlotName: "mem", Quantity: ptr("0.5")}, {SlotName: "x"}},
		Counts:             resourcepolicy.Counts{MaxTier: ptr(100), ContainerUidMin: ptr(1000), ContainerUidMax: ptr(2000)},
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid input = %v", err)
	}
	limit := func(name string, q *string) []resourcepolicy.Limit {
		return []resourcepolicy.Limit{{SlotName: name, Quantity: q}}
	}
	for name, in := range map[string]resourcepolicy.CreateInput{
		"an empty name":           {Name: ""},
		"a long name":             {Name: strings.Repeat("a", 257)},
		"an unknown mode":         {Name: "a", DefaultForUnspecified: ptr(resourcepolicy.DefaultForUnspecified("MAYBE"))},
		"a repeated slot":         {Name: "a", TotalResourceSlots: append(limit("cpu", nil), limit("cpu", nil)...)},
		"a negative amount":       {Name: "a", TotalResourceSlots: limit("cpu", ptr("-1"))},
		"a text amount":           {Name: "a", TotalResourceSlots: limit("cpu", ptr("many"))},
		"an empty slot name":      {Name: "a", TotalResourceSlots: limit("", nil)},
		"a pending repeat":        {Name: "a", MaxPendingSessionResourceSlots: append(limit("cpu", nil), limit("cpu", nil)...)},
		"too many integer digits": {Name: "a", TotalResourceSlots: limit("cpu", ptr("1234567890123456789"))},
		"too many decimals":       {Name: "a", TotalResourceSlots: limit("cpu", ptr("0.1234567"))},
		"a high tier":             {Name: "a", Counts: resourcepolicy.Counts{MaxTier: ptr(101)}},
		"a negative count":        {Name: "a", Counts: resourcepolicy.Counts{MaxNetworkCount: ptr(-1)}},
		"an inverted uid":         {Name: "a", Counts: resourcepolicy.Counts{ContainerUidMin: ptr(5), ContainerUidMax: ptr(4)}},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
}

func TestValidateLimitsAcceptsTheEdgeOfNumeric(t *testing.T) {
	for _, q := range []string{"999999999999999999", "0.123456", "000000000000000000001", "1.50000000", "0"} {
		if err := resourcepolicy.ValidateLimits(errcode.Create, "total", []resourcepolicy.Limit{{SlotName: "cpu", Quantity: ptr(q)}}); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}

func TestUpdateInput(t *testing.T) {
	if !(resourcepolicy.UpdateInput{}).IsEmpty() {
		t.Error("an empty input is not empty")
	}
	for name, in := range map[string]resourcepolicy.UpdateInput{
		"a cleared limit":    {MaxTier: patch.Null[int]()},
		"a cleared list":     {MaxPendingSessionResourceSlots: patch.Null[[]resourcepolicy.Limit]()},
		"an empty total":     {TotalResourceSlots: &[]resourcepolicy.Limit{}},
		"sudo":               {AllowSudo: patch.Set(false)},
		"a count":            {MaxNetworkCount: patch.Set(1)},
		"the default policy": {DefaultForUnspecified: ptr(resourcepolicy.Unlimited)},
	} {
		if in.IsEmpty() {
			t.Errorf("%s: the input is empty", name)
		}
	}
	for name, in := range map[string]resourcepolicy.UpdateInput{
		"a high tier":     {MaxTier: patch.Set(101)},
		"a negative uid":  {ContainerUidMin: patch.Set(-1)},
		"an inverted uid": {ContainerUidMin: patch.Set(5), ContainerUidMax: patch.Set(4)},
		"a long quantity": {TotalResourceSlots: &[]resourcepolicy.Limit{{SlotName: "cpu", Quantity: ptr("1234567890123456789")}}},
		"a repeated slot": {TotalResourceSlots: &[]resourcepolicy.Limit{{SlotName: "cpu"}, {SlotName: "cpu"}}},
	} {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
	if err := (resourcepolicy.UpdateInput{MaxTier: patch.Null[int](), MaxConcurrentSessions: patch.Set(3)}).Validate(); err != nil {
		t.Errorf("a valid update = %v", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	a := entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))
	if err := resourcepolicy.ValidateBulkIDs(errcode.Purge, []entity.ResourcePolicyID{a}); err != nil {
		t.Errorf("one id = %v", err)
	}
	for name, ids := range map[string][]entity.ResourcePolicyID{"none": nil, "a repeat": {a, a}} {
		if err := resourcepolicy.ValidateBulkIDs(errcode.Purge, ids); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
}
