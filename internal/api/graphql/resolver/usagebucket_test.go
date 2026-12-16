package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/usagebucketapi/usagebucketapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
)

func postUsageBucket(t *testing.T, ops *usagebucketapitest.Fake, q string, variables map[string]any) response {
	t.Helper()
	res := &resolver.Resolver{}
	res.UseDomainUsageBuckets(ops)
	res.UseProjectUsageBuckets(ops)
	res.UseUserUsageBuckets(ops)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), nil)
	body, err := json.Marshal(map[string]any{"query": q, "variables": variables})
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

func TestAdminUserUsageBucketsConvertTheArgumentsAndThePage(t *testing.T) {
	ops := &usagebucketapitest.Fake{Result: query.Result[usagebucket.Bucket]{
		Items: []usagebucket.Bucket{usagebucketapitest.Bucket(usagebucket.KindUser)}, Total: 4,
	}}
	r := postUsageBucket(t, ops, `query($f: AdminUserUsageBucketFilter, $o: [UserUsageBucketOrderBy!]) {
		adminUserUsageBuckets(filter: $f, orderBy: $o, limit: 5, offset: 1) { totalCount items {
			id fieldId periodStart periodEnd projectId userId
			resourceUsage { slotName quantity } averageDailyUsage { slotName quantity } usageCapacityRatio { slotName quantity } } } }`,
		map[string]any{
			"o": []any{map[string]any{"createdAt": "ASC"}, map[string]any{"periodStart": "DESC"}},
			"f": map[string]any{
				"periodStart": map[string]any{"after": "2026-11-30"},
				"userId":      map[string]any{"in": []string{"0192f4a0-0000-7000-8000-0000000000c1"}},
				"OR":          []any{map[string]any{"periodEnd": map[string]any{"equals": "2026-12-01"}}},
			},
		})
	if len(r.Errors) > 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := ops.Global
	if in == nil || *in.Page.Limit != 5 || *in.Page.Offset != 1 {
		t.Fatalf("input = %+v", in)
	}
	if len(in.Order) != 2 || in.Order[0].Field != usagebucket.OrderCreatedAt || in.Order[0].Direction != query.Asc ||
		in.Order[1].Field != usagebucket.OrderPeriodStart || in.Order[1].Direction != query.Desc {
		t.Errorf("order = %+v", in.Order)
	}
	f := in.Filter
	if f.PeriodStart == nil || f.PeriodStart.After == nil || !f.PeriodStart.After.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) ||
		f.UserID == nil || len(f.UserID.In) != 1 || len(f.Or) != 1 || f.Or[0].PeriodEnd == nil {
		t.Errorf("filter = %+v", f)
	}
	var page struct {
		TotalCount int              `json:"totalCount"`
		Items      []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(r.Data["adminUserUsageBuckets"], &page); err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 4 || len(page.Items) != 1 {
		t.Fatalf("page = %+v", page)
	}
	item := page.Items[0]
	if item["periodStart"] != "2026-12-01" || item["periodEnd"] != "2026-12-01" || item["userId"] != "0192f4a0-0000-7000-8000-0000000000c1" ||
		item["projectId"] != "0192f4a0-0000-7000-8000-0000000000b1" || item["fieldId"] != "0192f4a0-0000-7000-8000-000000000001" {
		t.Errorf("item = %v", item)
	}
	ratio := item["usageCapacityRatio"].([]any)
	if len(ratio) != 1 || ratio[0].(map[string]any)["quantity"] != "450.0625" {
		t.Errorf("usageCapacityRatio leaves out a slot with no capacity: %v", ratio)
	}
	if avg := item["averageDailyUsage"].([]any); avg[0].(map[string]any)["quantity"] != "3600.5" {
		t.Errorf("averageDailyUsage = %v", avg)
	}
}

func TestScopedDomainUsageBucketsPassTheResourceGroups(t *testing.T) {
	ops := &usagebucketapitest.Fake{}
	r := postUsageBucket(t, ops, `query($s: DomainUsageBucketScope!) { scopedDomainUsageBuckets(scope: $s) { totalCount } }`,
		map[string]any{"s": map[string]any{"resourceGroupIds": []string{"0192f4a0-0000-7000-8000-0000000000a1", "0192f4a0-0000-7000-8000-0000000000a2"}}})
	if len(r.Errors) > 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	if ops.Scoped == nil || len(ops.Scopes) != 2 || ops.Scopes[1].UUID().String() != "0192f4a0-0000-7000-8000-0000000000a2" {
		t.Errorf("scopes = %v", ops.Scopes)
	}
	if !ops.Scoped.Skip.Items {
		t.Errorf("a request that does not select items reads none: %+v", ops.Scoped.Skip)
	}
}

func TestAdminProjectUsageBucketAggregateConvertsTheGroups(t *testing.T) {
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
	r := postUsageBucket(t, ops, `query { adminProjectUsageBucketAggregate(
			groupBy: {periodStart: {interval: MONTH, timezone: "Asia/Seoul"}, slotName: {string: {includeNull: false}}},
			orderBy: [{resourceUsageSum: DESC}], limit: 5) {
		total { count resourceUsage { count sum min max } } groups { key { periodStart slotName projectId } count resourceUsage { sum } } } }`, nil)
	if len(r.Errors) > 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
	in := ops.AggregateIn
	if in == nil || len(in.GroupBy) != 2 || in.GroupBy[0].Field != usagebucket.GroupPeriodStart || in.GroupBy[0].Timezone != "Asia/Seoul" ||
		in.GroupBy[1].Field != usagebucket.GroupSlotName || !in.GroupBy[1].WithoutNull {
		t.Fatalf("input = %+v", in)
	}
	if len(in.Order) != 1 || in.Order[0].Field != usagebucket.PartUsageSum || in.Order[0].Direction != query.Desc || *in.Limit != 5 {
		t.Errorf("order = %+v", in.Order)
	}
	var out struct {
		Total struct {
			Count         int `json:"count"`
			ResourceUsage struct {
				Count int    `json:"count"`
				Sum   string `json:"sum"`
			} `json:"resourceUsage"`
		} `json:"total"`
		Groups []struct {
			Key   map[string]any `json:"key"`
			Count int            `json:"count"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(r.Data["adminProjectUsageBucketAggregate"], &out); err != nil {
		t.Fatal(err)
	}
	if out.Total.Count != 3 || out.Total.ResourceUsage.Count != 4 || out.Total.ResourceUsage.Sum != "10.5" {
		t.Errorf("total = %+v", out.Total)
	}
	if len(out.Groups) != 1 || out.Groups[0].Key["slotName"] != "cpu" || out.Groups[0].Key["projectId"] != nil || out.Groups[0].Count != 2 {
		t.Errorf("groups = %+v", out.Groups)
	}
}

func TestAggregateRejectsASlotNameThatIsNotAString(t *testing.T) {
	ops := &usagebucketapitest.Fake{}
	r := postUsageBucket(t, ops, `query { adminDomainUsageBucketAggregate(groupBy: {slotName: {uuid: {}}}) { total { count } } }`, nil)
	if len(r.Errors) == 0 || ops.AggregateIn != nil {
		t.Errorf("errors = %+v, called = %v", r.Errors, ops.AggregateIn != nil)
	}
}
