package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi/resourcepolicyapitest"
	"github.com/lablup/backend.ai/internal/api/resourceslottypeapi/resourceslottypeapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

func postPolicies(t *testing.T, policies *resourcepolicyapitest.Fake, slots *resourceslottypeapitest.Fake, q string) response {
	t.Helper()
	root := &resolver.Resolver{}
	root.UseResourcePolicies(policies)
	root.UseResourceSlotTypes(slots)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": q})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func TestCreatePolicyConvertsTheLimitsAndAnswersThem(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `mutation { adminCreateResourcePolicy(input: {
		name: "p", defaultForUnspecified: UNLIMITED, maxTier: 5,
		totalResourceSlots: [{slotName: "cpu", quantity: "8"}, {slotName: "mem"}]}) {
		name defaultForUnspecified totalResourceSlots { slotName quantity } maxPendingSessionResourceSlots { slotName } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := policies.Created
	if in.Name != "p" || len(in.TotalResourceSlots) != 2 || *in.TotalResourceSlots[0].Quantity != "8" || in.TotalResourceSlots[1].Quantity != nil ||
		in.Counts.MaxTier == nil || *in.Counts.MaxTier != 5 || *in.DefaultForUnspecified != resourcepolicy.Unlimited {
		t.Errorf("input = %+v", in)
	}
	var got struct {
		TotalResourceSlots []struct {
			SlotName string  `json:"slotName"`
			Quantity *string `json:"quantity"`
		} `json:"totalResourceSlots"`
		MaxPending []struct{} `json:"maxPendingSessionResourceSlots"`
	}
	if err := json.Unmarshal(r.Data["adminCreateResourcePolicy"], &got); err != nil {
		t.Fatal(err)
	}
	if len(got.TotalResourceSlots) != 2 || *got.TotalResourceSlots[0].Quantity != "8" || got.TotalResourceSlots[1].Quantity != nil || got.MaxPending != nil {
		t.Errorf("answer = %s", r.Data["adminCreateResourcePolicy"])
	}
}

func TestUpdatePolicyKeepsOmittedNullAndSet(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `mutation { updateResourcePolicy(id: "`+policies.Policy.ID.UUID().String()+`", input: {
		maxTier: null, maxConcurrentSessions: 4, maxPendingSessionResourceSlots: null}) { name } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := policies.Updated
	sessions, _ := in.MaxConcurrentSessions.Get()
	if !in.MaxTier.IsNull() || sessions != 4 || !in.MaxContainersPerSession.IsOmitted() || !in.MaxPendingSessionResourceSlots.IsNull() || in.TotalResourceSlots != nil {
		t.Errorf("input = %+v", in)
	}
}

func TestPolicySearchConvertsTheFilterAndRejectsRelations(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `query { adminResourcePolicies(filter: {name: {startsWith: "d"}, maxTier: {notEquals: 2}}, limit: 5, orderBy: [{name: ASC}]) { totalCount items { name } } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := policies.Searched
	if in.Filter.Name == nil || *in.Filter.Name.StartsWith != "d" || in.Filter.MaxTier == nil || *in.Filter.MaxTier.NotEquals != 2 ||
		*in.Page.Limit != 5 || len(in.Order) != 1 || in.Order[0].Field != resourcepolicy.OrderName {
		t.Errorf("input = %+v", in)
	}
	r = postPolicies(t, policies, slots, `query { adminResourcePolicies(filter: {users: {exists: true}}) { totalCount } }`)
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-policy_search_bad-request" {
		t.Errorf("errors = %+v, want one invalid input", r.Errors)
	}
}

func TestScopedPolicySearchConvertsTheScopes(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `query { scopedResourcePolicies(scope: {userIds: ["0197a000-0000-7000-8000-000000000001"], projectIds: ["0197a000-0000-7000-8000-000000000002"]}) { totalCount } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if len(policies.Scopes) != 2 || policies.Scopes[0].Kind != resourcepolicy.ScopeUser || policies.Scopes[1].Kind != resourcepolicy.ScopeProject {
		t.Errorf("scopes = %+v", policies.Scopes)
	}
}

func TestPurgePolicyAnswersAConflict(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	policies.PurgeErr = errcode.NewEntity(resourcepolicy.Type(), errcode.Purge, errcode.Conflict)
	r := postPolicies(t, policies, slots, `mutation { purgeResourcePolicy(id: "`+policies.Policy.ID.UUID().String()+`") { name } }`)
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "resource-policy_purge_conflict" {
		t.Errorf("errors = %+v, want one conflict", r.Errors)
	}
}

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
