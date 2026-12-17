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
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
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

func TestPolicySearchConvertsTheFilterAndTheRelations(t *testing.T) {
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
	r = postPolicies(t, policies, slots, `query { adminResourcePolicies(filter: {users: {exists: false}, domains: {some: {name: {equals: "d"}}}}) { totalCount } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if users := policies.Searched.Filter.Users; users == nil || users.Exists == nil || *users.Exists {
		t.Errorf("users = %+v, want exists false", users)
	}
	if domains := policies.Searched.Filter.Domains; domains == nil || domains.Some == nil || *domains.Some.Name.Equals != "d" {
		t.Errorf("domains = %+v, want some name d", domains)
	}
}

func TestScopedPolicySearchConvertsTheScopes(t *testing.T) {
	policies, slots := resourcepolicyapitest.New(), resourceslottypeapitest.New()
	r := postPolicies(t, policies, slots, `query { scopedResourcePolicies(scope: {userIds: ["0197a000-0000-7000-8000-000000000001"], projectIds: ["0197a000-0000-7000-8000-000000000002"]}) { totalCount } }`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if len(policies.Scopes) != 2 || policies.Scopes[0].ID.Type != (entity.UserKind{}).Type() || policies.Scopes[1].ID.Type != (entity.ProjectKind{}).Type() {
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
