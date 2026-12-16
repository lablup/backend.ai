package userusagebucketsrest_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	userusagebucketsrest "github.com/lablup/backend.ai/internal/api/rest/userusagebuckets"
	"github.com/lablup/backend.ai/internal/api/usagebucketapi/usagebucketapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

const (
	kind       = usagebucket.KindUser
	adminPath  = "/api/v2/user-usage-buckets/search"
	scopedPath = "/api/v2/user-usage-buckets/scoped/search"
	aggPath    = "/api/v2/user-usage-buckets/aggregate"
)

func serve(ops *usagebucketapitest.Fake, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	userusagebucketsrest.Mount(mux, "/api", ops, validate.New())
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

func TestAdminSearchConvertsTheRequestAndThePage(t *testing.T) {
	ops := &usagebucketapitest.Fake{Result: query.Result[usagebucket.Bucket]{
		Items: []usagebucket.Bucket{usagebucketapitest.Bucket(kind)}, Total: 7,
	}}
	rec := serve(ops, adminPath, `{"limit":5,"offset":2,"order_by":[{"created_at":"asc"},{"period_start":"desc"}],
		"filter":{"id":{"equals":"0192f4a0-0000-7000-8000-000000000001"},"period_start":{"after":"2026-11-30","before":"2026-12-05"},
		"resource_group_id":{"in":["0192f4a0-0000-7000-8000-0000000000a1"]},
		"OR":[{"period_end":{"equals":"2026-12-01"}}],"NOT":[{"domain_id":{"not_equals":"0192f4a0-0000-7000-8000-0000000000d1"}}]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.Global
	if in == nil {
		t.Fatal("GlobalSearch was not called")
	}
	if *in.Page.Limit != 5 || *in.Page.Offset != 2 {
		t.Errorf("page = %+v", in.Page)
	}
	if len(in.Order) != 2 || in.Order[0] != (query.Order[usagebucket.OrderField]{Field: usagebucket.OrderCreatedAt, Direction: query.Asc}) ||
		in.Order[1] != (query.Order[usagebucket.OrderField]{Field: usagebucket.OrderPeriodStart, Direction: query.Desc}) {
		t.Errorf("order = %+v", in.Order)
	}
	f := in.Filter
	if f.ID == nil || f.ResourceGroupID == nil || len(f.ResourceGroupID.In) != 1 {
		t.Errorf("uuid filters = %+v %+v", f.ID, f.ResourceGroupID)
	}
	if f.PeriodStart == nil || f.PeriodStart.After == nil || !f.PeriodStart.After.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) ||
		f.PeriodStart.Before == nil || !f.PeriodStart.Before.Equal(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("period_start = %+v", f.PeriodStart)
	}
	if len(f.Or) != 1 || f.Or[0].PeriodEnd == nil || len(f.Not) != 1 || f.Not[0].DomainID == nil || f.Not[0].DomainID.NotEquals == nil {
		t.Errorf("nested filters = %+v %+v", f.Or, f.Not)
	}

	got := decode(t, rec)
	if got["total_count"] != float64(7) {
		t.Errorf("total_count = %v", got["total_count"])
	}
	item := got["items"].([]any)[0].(map[string]any)
	if item["id"] != "0192f4a0-0000-7000-8000-000000000001" || item["period_start"] != "2026-12-01" || item["period_end"] != "2026-12-01" ||
		item["resource_group_id"] != "0192f4a0-0000-7000-8000-0000000000a1" || item["domain_id"] != "0192f4a0-0000-7000-8000-0000000000d1" {
		t.Errorf("item = %v", item)
	}
	if item["project_id"] != "0192f4a0-0000-7000-8000-0000000000b1" || item["user_id"] != "0192f4a0-0000-7000-8000-0000000000c1" {
		t.Errorf("project_id, user_id = %v %v", item["project_id"], item["user_id"])
	}
	usage := item["resource_usage"].([]any)
	if len(usage) != 2 || usage[0].(map[string]any)["slot_name"] != "cpu" || usage[0].(map[string]any)["quantity"] != "3600.5" {
		t.Errorf("resource_usage = %v", usage)
	}
	average := item["average_daily_usage"].([]any)
	if average[0].(map[string]any)["quantity"] != "3600.5" {
		t.Errorf("average_daily_usage = %v", average)
	}
	ratio := item["usage_capacity_ratio"].([]any)
	if len(ratio) != 1 || ratio[0].(map[string]any)["slot_name"] != "cpu" || ratio[0].(map[string]any)["quantity"] != "450.0625" {
		t.Errorf("usage_capacity_ratio leaves out a slot with no capacity: %v", ratio)
	}
}

func TestScopedSearchPassesTheResourceGroups(t *testing.T) {
	ops := &usagebucketapitest.Fake{}
	rec := serve(ops, scopedPath, `{"scope":{"resource_group_ids":["0192f4a0-0000-7000-8000-0000000000a1","0192f4a0-0000-7000-8000-0000000000a2"]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(ops.Scopes) != 2 || ops.Scopes[1].UUID() != uuid.MustParse("0192f4a0-0000-7000-8000-0000000000a2") || ops.Scoped == nil {
		t.Errorf("scopes = %v", ops.Scopes)
	}
	if items := decode(t, rec)["items"]; items == nil || len(items.([]any)) != 0 {
		t.Errorf("an empty page has an empty list: %v", items)
	}
}

func TestScopedSearchRejectsAnEmptyScope(t *testing.T) {
	ops := &usagebucketapitest.Fake{}
	rec := serve(ops, scopedPath, `{"scope":{"resource_group_ids":[]}}`)
	if rec.Code != http.StatusBadRequest || ops.Scoped != nil {
		t.Errorf("status = %d, called = %v", rec.Code, ops.Scoped != nil)
	}
}

func TestAggregateConvertsTheGroupsAndTheKeys(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cpu := "cpu"
	sum, min, max := query.Decimal("10.5"), query.Decimal("1"), query.Decimal("9.5")
	ops := &usagebucketapitest.Fake{Aggregate: query.AggregateResult{
		Total: query.AggregateValues{Count: 3, Decimals: []query.DecimalValue{{Count: 4, Sum: &sum, Min: &min, Max: &max}}},
		Groups: []query.AggregateGroup{{
			Keys:   []query.GroupKey{{Time: &start}, {Text: &cpu}},
			Values: query.AggregateValues{Count: 2, Decimals: []query.DecimalValue{{Count: 2, Sum: &sum}}},
		}},
	}}
	rec := serve(ops, aggPath, `{"group_by":{"slot_name":{"string":{"include_null":false}},"period_start":{"interval":"month","timezone":"Asia/Seoul"}},
		"order_by":[{"resource_usage_sum":"desc"},{"count":"asc"}],"limit":5}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	in := ops.AggregateIn
	if in == nil || len(in.GroupBy) != 2 || in.GroupBy[0].Field != usagebucket.GroupPeriodStart || in.GroupBy[0].Interval != query.Month ||
		in.GroupBy[0].Timezone != "Asia/Seoul" || in.GroupBy[1].Field != usagebucket.GroupSlotName || !in.GroupBy[1].WithoutNull {
		t.Fatalf("group by = %+v", in)
	}
	if len(in.Order) != 2 || in.Order[0].Field != usagebucket.PartUsageSum || in.Order[0].Direction != query.Desc || in.Order[1].Field != usagebucket.PartCount || *in.Limit != 5 {
		t.Errorf("order = %+v limit = %v", in.Order, in.Limit)
	}
	got := decode(t, rec)
	total := got["total"].(map[string]any)
	if total["count"] != float64(3) || total["resource_usage"].(map[string]any)["sum"] != "10.5" || total["resource_usage"].(map[string]any)["count"] != float64(4) {
		t.Errorf("total = %v", total)
	}
	group := got["groups"].([]any)[0].(map[string]any)
	key := group["key"].(map[string]any)
	if key["period_start"] != "2026-12-01T00:00:00Z" || key["slot_name"] != "cpu" || group["count"] != float64(2) {
		t.Errorf("group = %v", group)
	}
	if _, ok := key["user_id"]; ok {
		t.Errorf("a field that is not in group_by is in the key: %v", key)
	}
}

func TestAggregateRejectsASlotNameThatIsNotAString(t *testing.T) {
	ops := &usagebucketapitest.Fake{}
	rec := serve(ops, aggPath, `{"group_by":{"slot_name":{"uuid":{}}}}`)
	if rec.Code != http.StatusBadRequest || ops.AggregateIn != nil {
		t.Errorf("status = %d, called = %v", rec.Code, ops.AggregateIn != nil)
	}
}

func TestAnErrorOfTheOperationIsTheResponse(t *testing.T) {
	ops := &usagebucketapitest.Fake{Err: errcode.NewEntity(kind.Type(), errcode.Search, errcode.Forbidden)}
	for _, path := range []string{adminPath, aggPath} {
		if rec := serve(ops, path, `{}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403, body %s", path, rec.Code, rec.Body)
		}
	}
}
