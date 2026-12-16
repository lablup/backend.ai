package resourcepoliciesrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/resourcepolicyapi/resourcepolicyapitest"
	resourcepoliciesrest "github.com/lablup/backend.ai/internal/api/rest/resourcepolicies"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

func newAPI(t *testing.T) (*http.ServeMux, *resourcepolicyapitest.Fake) {
	t.Helper()
	f := resourcepolicyapitest.New()
	mux := http.NewServeMux()
	resourcepoliciesrest.Mount(mux, "/api", f, validate.New())
	return mux, f
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/resource-policies"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCreateConvertsTheLimitsAndAnswersThem(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "", `{"name":"p","total_resource_slots":[{"slot_name":"cpu","quantity":"8"},{"slot_name":"mem"}],"max_tier":5,"default_for_unspecified":"unlimited"}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Created
	if in.Name != "p" || len(in.TotalResourceSlots) != 2 || *in.TotalResourceSlots[0].Quantity != "8" || in.TotalResourceSlots[1].Quantity != nil ||
		in.Counts.MaxTier == nil || *in.Counts.MaxTier != 5 || in.DefaultForUnspecified == nil || *in.DefaultForUnspecified != resourcepolicy.Unlimited ||
		in.MaxPendingSessionResourceSlots != nil {
		t.Errorf("input = %+v", in)
	}
	slots, _ := body["total_resource_slots"].([]any)
	if len(slots) != 2 || body["default_for_unspecified"] != "limited" || body["max_pending_session_resource_slots"] != nil {
		t.Errorf("body = %v", body)
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAPI(t)
	for _, b := range []string{
		`{}`, `{"name":"","total_resource_slots":[]}`, `{"name":"a"}`,
		`{"name":"a","total_resource_slots":[{"slot_name":"cpu"},{"slot_name":"cpu"}]}`,
		`{"name":"a","total_resource_slots":[],"max_tier":101}`,
	} {
		if status, _ := do(mux, http.MethodPost, "", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestUpdateKeepsOmittedNullAndSet(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPatch, "/"+f.Policy.ID.UUID().String(),
		`{"max_tier":null,"max_concurrent_sessions":4,"max_pending_session_resource_slots":null,"total_resource_slots":[{"slot_name":"cpu","quantity":"2"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Updated
	sessions, _ := in.MaxConcurrentSessions.Get()
	if !in.MaxTier.IsNull() || sessions != 4 || !in.MaxContainersPerSession.IsOmitted() ||
		!in.MaxPendingSessionResourceSlots.IsNull() || in.TotalResourceSlots == nil || len(*in.TotalResourceSlots) != 1 {
		t.Errorf("input = %+v", in)
	}
}

func TestSearchConvertsTheFilter(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/search", `{"filter":{"name":{"starts_with":"d"},"max_tier":{"not_equals":2},"allow_sudo":true},"limit":5,"order_by":[{"name":"asc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Searched
	if in.Filter.Name == nil || *in.Filter.Name.StartsWith != "d" || in.Filter.MaxTier == nil || *in.Filter.MaxTier.NotEquals != 2 ||
		in.Filter.AllowSudo == nil || !*in.Filter.AllowSudo || *in.Page.Limit != 5 ||
		len(in.Order) != 1 || in.Order[0].Field != resourcepolicy.OrderName {
		t.Errorf("input = %+v", in)
	}
}

func TestSearchRejectsTheRelationFilters(t *testing.T) {
	mux, _ := newAPI(t)
	if status, _ := do(mux, http.MethodPost, "/search", `{"filter":{"users":{"exists":true}}}`); status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
}

func TestScopedSearchConvertsTheScopes(t *testing.T) {
	mux, f := newAPI(t)
	const user, domain = "0197a000-0000-7000-8000-000000000001", "0197a000-0000-7000-8000-000000000002"
	status, body := do(mux, http.MethodPost, "/scoped/search", `{"scope":{"user_ids":["`+user+`"],"domain_ids":["`+domain+`"]}}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if len(f.Scopes) != 2 || f.Scopes[0].ID.Type != (entity.UserKind{}).Type() || f.Scopes[1].ID.Type != (entity.DomainKind{}).Type() {
		t.Errorf("scopes = %+v", f.Scopes)
	}
	if status, _ := do(mux, http.MethodPost, "/scoped/search", `{"scope":{}}`); status != http.StatusBadRequest {
		t.Errorf("an empty scope: status = %d, want 400", status)
	}
}

func TestAggregateAnswersTheCount(t *testing.T) {
	mux, f := newAPI(t)
	f.AggregateRes.Total.Count = 4
	status, body := do(mux, http.MethodPost, "/aggregate", `{"filter":{"name":{"contains":"a"}}}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if total, _ := body["total"].(map[string]any); total["count"] != float64(4) || f.Aggregated.Filter.Name == nil {
		t.Errorf("body = %v, input = %+v", body, f.Aggregated)
	}
}

func TestPurgeAnswersAConflict(t *testing.T) {
	mux, f := newAPI(t)
	f.PurgeErr = errcode.NewEntity(resourcepolicy.Type(), errcode.Purge, errcode.Conflict)
	if status, _ := do(mux, http.MethodPost, "/"+f.Policy.ID.UUID().String()+"/purge", ""); status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
	f.PurgeErr = nil
	if status, _ := do(mux, http.MethodPost, "/"+f.Policy.ID.UUID().String()+"/purge", ""); status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
}

func TestAssignmentOperationsAreNotImplemented(t *testing.T) {
	mux, _ := newAPI(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
		"/api/v2/user-resource-group-assignments/0197a000-0000-7000-8000-000000000001", strings.NewReader(`{"items":[]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", rec.Code)
	}
}
