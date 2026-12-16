package resourceslottypesrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/resourceslottypeapi/resourceslottypeapitest"
	resourceslottypesrest "github.com/lablup/backend.ai/internal/api/rest/resourceslottypes"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
)

func newAPI(t *testing.T) (*http.ServeMux, *resourceslottypeapitest.Fake) {
	t.Helper()
	f := resourceslottypeapitest.New()
	mux := http.NewServeMux()
	resourceslottypesrest.Mount(mux, "/api", f, validate.New())
	return mux, f
}

func do(mux *http.ServeMux, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequestWithContext(context.Background(), method, "/api/v2/resource-slot-types"+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCreateConvertsTheBody(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "", `{"slot_name":"cuda.device","slot_type":"unique","required":true,"rank":3}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Created
	if in.SlotName != "cuda.device" || in.SlotType != resourceslottype.KindUnique || in.Required == nil || !*in.Required || in.Rank == nil || *in.Rank != 3 {
		t.Errorf("input = %+v", in)
	}
	if body["slot_name"] != "cpu" || body["slot_type"] != "count" {
		t.Errorf("body = %v", body)
	}
}

func TestCreateRejectsAnInvalidBody(t *testing.T) {
	mux, _ := newAPI(t)
	for _, b := range []string{`{}`, `{"slot_name":"","slot_type":"count"}`, `{"slot_name":"a","slot_type":"other"}`} {
		if status, _ := do(mux, http.MethodPost, "", b); status != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", b, status)
		}
	}
}

func TestSearchConvertsTheFilterAndTheOrder(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPost, "/search", `{"filter":{"slot_name":{"starts_with":"cuda"},"slot_type":{"in":["count","bytes"]},"enabled":true},"limit":5,"order_by":[{"rank":"asc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	in := f.Searched
	if in.Filter.SlotName == nil || *in.Filter.SlotName.StartsWith != "cuda" || in.Filter.SlotType == nil || len(in.Filter.SlotType.In) != 2 ||
		in.Filter.Enabled == nil || !*in.Filter.Enabled || *in.Page.Limit != 5 ||
		len(in.Order) != 1 || in.Order[0].Field != resourceslottype.OrderRank || in.Order[0].Direction != query.Asc {
		t.Errorf("input = %+v", in)
	}
}

func TestPublicSearchAnswersAPage(t *testing.T) {
	mux, _ := newAPI(t)
	status, body := do(mux, http.MethodPost, "/public/search", `{}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if items, _ := body["items"].([]any); len(items) != 1 || body["total_count"] != float64(1) {
		t.Errorf("body = %v", body)
	}
}

func TestUpdateConvertsTheBody(t *testing.T) {
	mux, f := newAPI(t)
	status, body := do(mux, http.MethodPatch, "/"+f.Slot.ID.UUID().String(), `{"enabled":false,"display_name":"CPU"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if f.Updated.Enabled == nil || *f.Updated.Enabled || f.Updated.DisplayName == nil || *f.Updated.DisplayName != "CPU" {
		t.Errorf("input = %+v", f.Updated)
	}
}

func TestAggregateGroupsByTheSlotType(t *testing.T) {
	mux, f := newAPI(t)
	text := "count"
	f.AggregateRes = query.AggregateResult{
		Total:  query.AggregateValues{Count: 3},
		Groups: []query.AggregateGroup{{Keys: []query.GroupKey{{Text: &text}}, Values: query.AggregateValues{Count: 3}}},
	}
	status, body := do(mux, http.MethodPost, "/aggregate", `{"group_by":{"slot_type":{}},"order_by":[{"count":"desc"}]}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if len(f.Aggregated.GroupBy) != 1 || f.Aggregated.GroupBy[0].Field != resourceslottype.GroupSlotType ||
		len(f.Aggregated.Order) != 1 || f.Aggregated.Order[0].Field != resourceslottype.PartCount {
		t.Errorf("input = %+v", f.Aggregated)
	}
	groups, _ := body["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("body = %v", body)
	}
	if key, _ := groups[0].(map[string]any)["key"].(map[string]any); key["slot_type"] != "count" {
		t.Errorf("key = %v", key)
	}
}

func TestPurgeAnswersAConflict(t *testing.T) {
	mux, f := newAPI(t)
	f.PurgeErr = errcode.NewEntity(resourceslottype.Type(), errcode.Purge, errcode.Conflict)
	status, _ := do(mux, http.MethodPost, "/"+f.Slot.ID.UUID().String()+"/purge", "")
	if status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
}
