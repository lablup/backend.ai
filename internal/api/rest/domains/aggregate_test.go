package domainsrest_test

import (
	"net/http"
	"strings"
	"testing"
)

func seedAggregate(t *testing.T) *api {
	t.Helper()
	a := newAPI(t)
	a.env.Create(t, "alpha")
	a.env.Create(t, "beta")
	gone := a.env.Create(t, "gone")
	if _, err := a.env.Store.SoftDelete(a.env.Admin, gone.ID); err != nil {
		t.Fatal(err)
	}
	return a
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%v is not an object", v)
	}
	return m
}

func TestAggregateTotalEqualsTheSearch(t *testing.T) {
	a := seedAggregate(t)
	for _, filter := range []string{`{}`, `{"filter":{"state":{"in":["ready","deleted"]}}}`, `{"filter":{"name":{"starts_with":"a"}}}`} {
		found := a.admin(t, http.MethodPost, "/search", filter)
		r := a.admin(t, http.MethodPost, "/aggregate", filter)
		wantStatus(t, r, http.StatusOK, "")
		total := asMap(t, r.body["total"])
		if total["count"] != found.body["total_count"] {
			t.Errorf("%s: aggregate count = %v, search total_count = %v", filter, total["count"], found.body["total_count"])
		}
		if groups, _ := r.body["groups"].([]any); len(groups) != 0 {
			t.Errorf("groups = %v, want none with no group_by", groups)
		}
	}
}

func TestAggregateValuesAndGroups(t *testing.T) {
	a := seedAggregate(t)
	r := a.admin(t, http.MethodPost, "/aggregate", `{"filter":{"state":{"in":["ready","deleted"]}},"group_by":{"state":{},"desired_state":{}},"order_by":[{"count":"desc"},{"state":"asc"}]}`)
	wantStatus(t, r, http.StatusOK, "")
	total := asMap(t, r.body["total"])
	if total["count"] != float64(3) {
		t.Errorf("total = %v", total)
	}
	created := asMap(t, total["created_at"])
	if created["count"] != float64(3) || created["min"] == nil || created["max"] == nil {
		t.Errorf("created_at value = %v", created)
	}
	isDefault := asMap(t, total["is_default"])
	if isDefault["true_count"] != float64(0) || isDefault["false_count"] != float64(3) {
		t.Errorf("is_default value = %v", isDefault)
	}
	groups, _ := r.body["groups"].([]any)
	if len(groups) != 2 {
		t.Fatalf("groups = %v", groups)
	}
	first := asMap(t, groups[0])
	key := asMap(t, first["key"])
	if first["count"] != float64(2) || key["state"] != "ready" {
		t.Errorf("first group = %v", first)
	}
	if v, ok := key["desired_state"]; !ok || v != nil {
		t.Errorf("key = %v, want desired_state null", key)
	}
	if _, ok := key["created_at"]; ok {
		t.Errorf("key = %v, want created_at left out: it is not in group_by", key)
	}
}

func TestAggregateByTimeBucket(t *testing.T) {
	a := seedAggregate(t)
	r := a.admin(t, http.MethodPost, "/aggregate", `{"group_by":{"created_at":{"interval":"day","timezone":"Asia/Seoul"}},"limit":1}`)
	wantStatus(t, r, http.StatusOK, "")
	groups, _ := r.body["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %v", groups)
	}
	key := asMap(t, asMap(t, groups[0])["key"])
	if s, _ := key["created_at"].(string); s == "" {
		t.Errorf("key = %v, want a created_at bucket", key)
	}
	if asMap(t, r.body["total"])["count"] != float64(2) {
		t.Errorf("total = %v: a limit cuts the groups and not the total", r.body["total"])
	}
}

func TestAggregateErrors(t *testing.T) {
	a := seedAggregate(t)
	cases := []struct {
		name, body, code string
	}{
		{"an unknown time zone", `{"group_by":{"created_at":{"interval":"day","timezone":"Mars/Base"}}}`, "domain_search_bad-request"},
		{"a time group with no interval", `{"group_by":{"created_at":{"timezone":"UTC"}}}`, "request_validate_bad-request"},
		{"include_empty is not supported", `{"group_by":{"state":{"include_empty":true}}}`, "domain_search_bad-request"},
		{"three group fields", `{"group_by":{"state":{},"desired_state":{},"created_at":{"interval":"day","timezone":"UTC"}}}`, "domain_search_bad-request"},
		{"an order by a key that is not grouped", `{"group_by":{"state":{}},"order_by":[{"created_at":"asc"}]}`, "domain_search_bad-request"},
		{"an unknown order direction", `{"group_by":{"state":{}},"order_by":[{"state":"sideways"}]}`, "domain_search_bad-request"},
		{"an empty time zone", `{"group_by":{"created_at":{"interval":"day","timezone":""}}}`, "request_validate_bad-request"},
		{"a time zone over 64 characters", `{"group_by":{"created_at":{"interval":"day","timezone":"` + strings.Repeat("a", 65) + `"}}}`, "request_validate_bad-request"},
		{"an empty order_by", `{"order_by":[]}`, "request_validate_bad-request"},
		{"an order key with two properties", `{"order_by":[{"count":"asc","state":"asc"}]}`, "request_validate_bad-request"},
		{"a negative limit", `{"limit":-1}`, "request_validate_bad-request"},
		{"a limit over the maximum", `{"group_by":{"state":{}},"limit":101}`, "domain_search_bad-request"},
		{"a list operator of a string filter", `{"filter":{"name":{"in":["a"]}}}`, "domain_search_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantStatus(t, a.admin(t, http.MethodPost, "/aggregate", c.body), http.StatusBadRequest, c.code)
		})
	}
}

func TestAggregateMeasureWithNoValueLeavesOutMinAndMax(t *testing.T) {
	a := seedAggregate(t)
	r := a.admin(t, http.MethodPost, "/aggregate", `{"filter":{"name":{"starts_with":"zzz"}}}`)
	wantStatus(t, r, http.StatusOK, "")
	total := asMap(t, r.body["total"])
	for _, field := range []string{"created_at", "updated_at"} {
		m := asMap(t, total[field])
		if m["count"] != float64(0) {
			t.Errorf("%s = %v, want count 0", field, m)
		}
		for _, bound := range []string{"min", "max"} {
			if v, ok := m[bound]; ok {
				t.Errorf("%s.%s = %v, want the key left out when no row has a value", field, bound, v)
			}
		}
	}
}

func TestAggregateGate(t *testing.T) {
	a := seedAggregate(t)
	wantStatus(t, a.as(a.env.User).do(t, http.MethodPost, "/aggregate", `{}`), http.StatusForbidden, "domain_search_forbidden")
}
