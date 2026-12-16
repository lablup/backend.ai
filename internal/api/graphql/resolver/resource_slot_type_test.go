package resolver_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi/resourcepolicyapitest"
	"github.com/lablup/backend.ai/internal/api/resourceslottypeapi/resourceslottypeapitest"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

func TestSlotTypeCreateSearchAndAggregate(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `mutation { adminCreateResourceSlotType(input: {slotName: "cuda.device", slotType: UNIQUE, required: true}) { slotName slotType } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if in := slots.Created; in.SlotName != "cuda.device" || in.SlotType != resourceslottype.KindUnique || in.Required == nil || !*in.Required {
		t.Errorf("input = %+v", in)
	}
	r = postPolicies(t, policies, slots, `query { adminResourceSlotTypes(filter: {slotType: {in: [COUNT, BYTES]}, enabled: true}, orderBy: [{rank: ASC}]) { totalCount items { slotName slotType } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := slots.Searched
	if in.Filter.SlotType == nil || len(in.Filter.SlotType.In) != 2 || in.Filter.SlotType.In[0] != resourceslottype.KindCount ||
		len(in.Order) != 1 || in.Order[0].Field != resourceslottype.OrderRank {
		t.Errorf("input = %+v", in)
	}
	text := "count"
	slots.AggregateRes = query.AggregateResult{
		Total:  query.AggregateValues{Count: 3},
		Groups: []query.AggregateGroup{{Keys: []query.GroupKey{{Text: &text}}, Values: query.AggregateValues{Count: 3}}},
	}
	r = postPolicies(t, policies, slots, `query { adminResourceSlotTypeAggregate(groupBy: {slotType: {}}) { total { count } groups { key { slotType } count } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if !strings.Contains(string(r.Data["adminResourceSlotTypeAggregate"]), `"slotType":"COUNT"`) {
		t.Errorf("answer = %s", r.Data["adminResourceSlotTypeAggregate"])
	}
}

func TestPublicSlotTypesAnswerAPage(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `query { publicResourceSlotTypes { totalCount items { slotName } } }`)
	if len(r.Errors) != 0 || !strings.Contains(string(r.Data["publicResourceSlotTypes"]), `"slotName":"cpu"`) {
		t.Errorf("data = %s, errors = %+v", r.Data["publicResourceSlotTypes"], r.Errors)
	}
}
