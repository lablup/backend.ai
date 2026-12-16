package transitionhistoryrest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	transitionhistoryrest "github.com/lablup/backend.ai/internal/api/rest/transitionhistory"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

const (
	adminPath  = "/api/v2/transition-history/search/cursor"
	scopedPath = "/api/v2/transition-history/scoped/search/cursor"
)

func serve(ops *historyapitest.Fake, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	transitionhistoryrest.Mount(mux, "/api", ops, validate.New())
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q is not JSON: %v", rec.Body.String(), err)
	}
	return out
}

func TestGlobalSearchConvertsTheRequestAndTheConnection(t *testing.T) {
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(2), HasNext: true}}
	body := `{"after":"c0","limit":2,"filter":{
		"category":{"in":["desired_state"],"not_equals":"state"},
		"result":{"equals":"failure"},
		"target_type":{"equals":"domain"},
		"target_id":{"in":["0192f4a0-0000-7000-8000-00000000aaaa"]},
		"actor_type":{"equals":"worker"},
		"actor_id":{"not_equals":"0192f4a0-0000-7000-8000-00000000bbbb"},
		"to_state":{"starts_with":"del"},
		"created_at":{"after":"2026-12-01T00:00:00Z"},
		"OR":[{"from_state":{"equals":"ready"}}],
		"NOT":[{"AND":[{"result":{"equals":"success"}}]}]}}`
	rec := serve(ops, adminPath, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	in := ops.Global
	if in == nil {
		t.Fatal("GlobalSearch was not called")
	}
	if in.After == nil || *in.After != "c0" || in.Limit == nil || *in.Limit != 2 {
		t.Errorf("page arguments = %v %v", in.After, in.Limit)
	}
	f := in.Filter
	if f.Category == nil || len(f.Category.In) != 1 || f.Category.In[0] != history.CategoryDesiredState ||
		f.Category.NotEquals == nil || *f.Category.NotEquals != history.CategoryState {
		t.Errorf("category = %+v", f.Category)
	}
	if f.Result == nil || *f.Result.Equals != history.ResultFailure {
		t.Errorf("result = %+v", f.Result)
	}
	if f.TargetType == nil || *f.TargetType.Equals != "domain" || f.ToState == nil || *f.ToState.StartsWith != "del" {
		t.Errorf("string filters = %+v %+v", f.TargetType, f.ToState)
	}
	if f.TargetID == nil || len(f.TargetID.In) != 1 || f.ActorID == nil || f.ActorID.NotEquals == nil || f.ActorType == nil || *f.ActorType.Equals != history.ActorWorker {
		t.Errorf("uuid filters = %+v %+v", f.TargetID, f.ActorID)
	}
	if f.CreatedAt == nil || f.CreatedAt.After == nil || f.CreatedAt.After.Year() != 2026 {
		t.Errorf("created_at = %+v", f.CreatedAt)
	}
	if len(f.Or) != 1 || *f.Or[0].FromState.Equals != "ready" || len(f.Not) != 1 || len(f.Not[0].And) != 1 {
		t.Errorf("nested filters = %+v %+v", f.Or, f.Not)
	}

	got := decode(t, rec)
	edges := got["edges"].([]any)
	if len(edges) != 2 {
		t.Fatalf("edges = %v", edges)
	}
	first := edges[0].(map[string]any)
	node := first["node"].(map[string]any)
	if first["cursor"] != "c1" || node["id"] != "0192f4a0-0000-7000-8000-000000000001" || node["target_type"] != "domain" ||
		node["category"] != "state" || node["from_state"] != "ready" || node["to_state"] != "deleted" ||
		fmt.Sprint(node["actor"]) != "map[type:user user_id:0192f4a0-0000-7000-8000-00000000bbbb]" || node["result"] != "success" || node["attempts"] != float64(1) {
		t.Errorf("first edge = %v", first)
	}
	if node["error_code"] != nil || node["message"] != nil {
		t.Errorf("a failure field of a success = %v %v", node["error_code"], node["message"])
	}
	info := got["page_info"].(map[string]any)
	if info["has_next_page"] != true || info["has_previous_page"] != false || info["start_cursor"] != "c1" || info["end_cursor"] != "c2" {
		t.Errorf("page_info = %v", info)
	}
}

func TestEachKindOfActorIsItsVariant(t *testing.T) {
	items := historyapitest.Items(2)
	items[1].Record.ActorType, items[1].Record.ActorID = history.ActorWorker, nil
	rec := serve(&historyapitest.Fake{Page: history.CursorPage{Items: items}}, adminPath, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	edges := decode(t, rec)["edges"].([]any)
	actor := func(i int) map[string]any {
		return edges[i].(map[string]any)["node"].(map[string]any)["actor"].(map[string]any)
	}
	if got := fmt.Sprint(actor(0)); got != "map[type:user user_id:0192f4a0-0000-7000-8000-00000000bbbb]" {
		t.Errorf("user actor = %s", got)
	}
	if got := fmt.Sprint(actor(1)); got != "map[type:worker]" {
		t.Errorf("worker actor = %s, want only the type", got)
	}
}

func TestAnEmptyActorTypeFilterIsBadRequest(t *testing.T) {
	ops := &historyapitest.Fake{}
	rec := serve(ops, adminPath, `{"filter":{"actor_type":{"in":[]}}}`)
	if rec.Code != http.StatusBadRequest || decode(t, rec)["error_code"] != "request_validate_bad-request" || ops.Global != nil {
		t.Errorf("status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestAnEmptyPageHasNoCursors(t *testing.T) {
	rec := serve(&historyapitest.Fake{}, adminPath, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)
	if edges, ok := got["edges"].([]any); !ok || len(edges) != 0 {
		t.Errorf("edges = %v, want an empty list", got["edges"])
	}
	info := got["page_info"].(map[string]any)
	if info["has_next_page"] != false || info["start_cursor"] != nil || info["end_cursor"] != nil {
		t.Errorf("page_info = %v", info)
	}
}

func TestScopedSearchConvertsTheTarget(t *testing.T) {
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(1)}}
	id := "0192f4a0-0000-7000-8000-00000000aaaa"
	rec := serve(ops, scopedPath, `{"target":{"type":"domain","id":"`+id+`"},"limit":5,"filter":{"category":{"equals":"desired_state"}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.Scoped
	if in == nil || len(ops.Targets) != 1 || ops.Targets[0].Type != "domain" || ops.Targets[0].ID != uuid.MustParse(id) || *in.Limit != 5 || in.After != nil {
		t.Fatalf("input = %+v", in)
	}
	if in.Filter.Category == nil || *in.Filter.Category.Equals != history.CategoryDesiredState {
		t.Errorf("filter = %+v", in.Filter)
	}
	if ops.Global != nil {
		t.Error("the global search was called")
	}
}

func TestRequestRulesAnswerBadRequest(t *testing.T) {
	id := "0192f4a0-0000-7000-8000-00000000aaaa"
	cases := []struct {
		name, path, body, code string
	}{
		{"an empty target type", scopedPath, `{"target":{"type":"","id":"` + id + `"}}`, "request_validate_bad-request"},
		{"a target type over 64 characters", scopedPath, `{"target":{"type":"` + strings.Repeat("x", 65) + `","id":"` + id + `"}}`, "request_validate_bad-request"},
		{"no target", scopedPath, `{}`, "request_validate_bad-request"},
		{"a target with no id", scopedPath, `{"target":{"type":"domain"}}`, "request_validate_bad-request"},
		{"a target with a nil id", scopedPath, `{"target":{"type":"domain","id":"00000000-0000-0000-0000-000000000000"}}`, "request_validate_bad-request"},
		{"an empty target", scopedPath, `{"target":{}}`, "request_validate_bad-request"},
		{"an empty category list", adminPath, `{"filter":{"category":{"in":[]}}}`, "request_validate_bad-request"},
		{"an empty AND", adminPath, `{"filter":{"AND":[]}}`, "request_validate_bad-request"},
		{"an empty nested NOT", scopedPath, `{"target":{"type":"domain","id":"` + id + `"},"filter":{"OR":[{"NOT":[]}]}}`, "request_validate_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops := &historyapitest.Fake{}
			rec := serve(ops, c.path, c.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			if code := decode(t, rec)["error_code"]; code != c.code {
				t.Errorf("error_code = %v, want %s", code, c.code)
			}
			if ops.Global != nil || ops.Scoped != nil {
				t.Error("the operation ran for a bad request")
			}
		})
	}
}

func TestAnErrorOfTheOperationIsTheProblem(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"forbidden", errcode.NewEntity(entity.TransitionHistoryKind{}.FieldType(), errcode.Search, errcode.Forbidden), http.StatusForbidden, "transition-history_search_forbidden"},
		{"bad cursor", errcode.NewEntity(entity.TransitionHistoryKind{}.FieldType(), errcode.Search, errcode.InvalidInput), http.StatusBadRequest, "transition-history_search_bad-request"},
		{"internal", errcode.NewEntity(entity.TransitionHistoryKind{}.FieldType(), errcode.Search, errcode.Internal), http.StatusInternalServerError, "transition-history_search_internal"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, path := range []string{adminPath, scopedPath} {
				body := `{"target":{"type":"domain","id":"0192f4a0-0000-7000-8000-00000000aaaa"}}`
				rec := serve(&historyapitest.Fake{Err: c.err}, path, body)
				if rec.Code != c.status || decode(t, rec)["error_code"] != c.code {
					t.Errorf("%s: status %d, body %s", path, rec.Code, rec.Body)
				}
			}
		})
	}
}

func TestStringFilterWithoutListOperatorsPasses(t *testing.T) {
	ops := &historyapitest.Fake{}
	rec := serve(ops, adminPath, `{"filter":{"from_state":{"i_contains":"rea","not_equals":"x"}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := ops.Global.Filter.FromState
	if got == nil || got.IContains == nil || *got.IContains != "rea" || got.NotEquals == nil || *got.NotEquals != "x" {
		t.Errorf("from_state = %+v", got)
	}
}

// A REST search reads every part of the answer.
func TestSearchesSkipNothing(t *testing.T) {
	ops := &historyapitest.Fake{Page: history.CursorPage{Items: historyapitest.Items(1)}}
	for _, path := range []string{adminPath, scopedPath} {
		body := `{}`
		if path == scopedPath {
			body = `{"target":{"type":"domain","id":"0192f4a0-0000-7000-8000-00000000aaaa"}}`
		}
		if rec := serve(ops, path, body); rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body %s", path, rec.Code, rec.Body)
		}
	}
	if ops.Global == nil || ops.Global.Skip != (query.Skip{}) || ops.Scoped == nil || ops.Scoped.Skip != (query.Skip{}) {
		t.Errorf("skips = %+v %+v, want none", ops.Global, ops.Scoped)
	}
}

// The observed_state category reaches the filter of the search.
func TestObservedStateCategoryReachesTheFilter(t *testing.T) {
	ops := &historyapitest.Fake{}
	rec := serve(ops, adminPath, `{"filter":{"category":{"in":["state","observed_state"]}}}`)
	if rec.Code != http.StatusOK || ops.Global == nil || len(ops.Global.Filter.Category.In) != 2 || ops.Global.Filter.Category.In[1] != history.CategoryObservedState {
		t.Errorf("status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestAStringListOperatorReachesTheFilter(t *testing.T) {
	ops := &historyapitest.Fake{}
	rec := serve(ops, adminPath, `{"filter":{"to_state":{"in":["a","b"]},"NOT":[{"from_state":{"i_not_in":["c"]}}]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	f := ops.Global.Filter
	if f.ToState == nil || !slices.Equal(f.ToState.In, []string{"a", "b"}) || len(f.Not) != 1 || !slices.Equal(f.Not[0].FromState.INotIn, []string{"c"}) {
		t.Errorf("filter = %+v", f)
	}
}
