package resolver_test

import (
	"encoding/json"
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

type aggregateValues struct {
	Count     int
	CreatedAt struct {
		Count    int
		Min, Max *string
	}
	IsDefault struct{ Count, TrueCount, FalseCount int }
}

type aggregateAnswer struct {
	Total  aggregateValues
	Groups []struct {
		Key struct {
			State        *string
			DesiredState *string
			CreatedAt    *string
		}
		aggregateValues
	}
}

const aggregateValueFields = `count createdAt { count min max } isDefault { count trueCount falseCount }`

func TestGlobalDomainAggregateTotalEqualsTheSearch(t *testing.T) {
	a := seedAggregate(t)
	for _, filter := range []string{`null`, `{state: {in: [READY, DELETED]}}`, `{name: {startsWith: "a"}}`} {
		r := a.admin(t, `query { adminDomains(filter: `+filter+`) { totalCount } adminDomainAggregate(filter: `+filter+`) { total { count } groups { count } } }`, nil)
		wantOK(t, r)
		var page struct{ TotalCount int }
		var agg struct {
			Total  struct{ Count int }
			Groups []struct{ Count int }
		}
		if err := json.Unmarshal(r.Data["adminDomains"], &page); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(r.Data["adminDomainAggregate"], &agg); err != nil {
			t.Fatal(err)
		}
		if agg.Total.Count != page.TotalCount || len(agg.Groups) != 0 {
			t.Errorf("%s: aggregate = %+v, search total = %d", filter, agg, page.TotalCount)
		}
	}
}

func TestGlobalDomainAggregateValuesAndGroups(t *testing.T) {
	a := seedAggregate(t)
	r := a.admin(t, `query { adminDomainAggregate(filter: {state: {in: [READY, DELETED]}}, groupBy: {state: {}, desiredState: {}}, orderBy: [{count: DESC}, {state: ASC}]) {
		total { `+aggregateValueFields+` } groups { key { state desiredState createdAt } `+aggregateValueFields+` } } }`, nil)
	wantOK(t, r)
	var agg aggregateAnswer
	if err := json.Unmarshal(r.Data["adminDomainAggregate"], &agg); err != nil {
		t.Fatal(err)
	}
	if agg.Total.Count != 3 || agg.Total.CreatedAt.Count != 3 || agg.Total.CreatedAt.Min == nil || agg.Total.IsDefault.FalseCount != 3 {
		t.Errorf("total = %+v", agg.Total)
	}
	if len(agg.Groups) != 2 {
		t.Fatalf("groups = %+v", agg.Groups)
	}
	g := agg.Groups[0]
	if g.Count != 2 || g.Key.State == nil || *g.Key.State != "READY" || g.Key.DesiredState != nil || g.Key.CreatedAt != nil {
		t.Errorf("first group = %+v", g)
	}
	if g := agg.Groups[1]; g.Count != 1 || *g.Key.State != "DELETED" {
		t.Errorf("second group = %+v", g)
	}
}

func TestGlobalDomainAggregateByTimeBucket(t *testing.T) {
	a := seedAggregate(t)
	r := a.admin(t, `query { adminDomainAggregate(groupBy: {createdAt: {interval: DAY, timezone: "Asia/Seoul"}}, limit: 1) { total { count } groups { key { createdAt } count } } }`, nil)
	wantOK(t, r)
	var agg aggregateAnswer
	if err := json.Unmarshal(r.Data["adminDomainAggregate"], &agg); err != nil {
		t.Fatal(err)
	}
	if agg.Total.Count != 2 || len(agg.Groups) != 1 || agg.Groups[0].Key.CreatedAt == nil {
		t.Errorf("answer = %+v", agg)
	}
}

func TestGlobalDomainAggregateErrors(t *testing.T) {
	a := seedAggregate(t)
	cases := []struct{ name, args, code string }{
		{"an unknown time zone", `groupBy: {createdAt: {interval: DAY, timezone: "Mars/Base"}}`, "domain_search_bad-request"},
		{"an empty time zone", `groupBy: {createdAt: {interval: DAY, timezone: ""}}`, "request_validate_bad-request"},
		{"a time zone over 64 characters", `groupBy: {createdAt: {interval: DAY, timezone: "` + strings.Repeat("a", 65) + `"}}`, "request_validate_bad-request"},
		{"includeEmpty is not supported", `groupBy: {state: {includeEmpty: true}}`, "domain_search_bad-request"},
		{"three group fields", `groupBy: {state: {}, desiredState: {}, createdAt: {interval: DAY, timezone: "UTC"}}`, "domain_search_bad-request"},
		{"an order by a key that is not grouped", `groupBy: {state: {}}, orderBy: [{createdAt: ASC}]`, "domain_search_bad-request"},
		{"an empty orderBy", `orderBy: []`, "request_validate_bad-request"},
		{"an order key with two fields", `orderBy: [{count: ASC, state: ASC}]`, ""},
		{"a limit over the maximum", `groupBy: {state: {}}, limit: 101`, "domain_search_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := a.admin(t, `query { adminDomainAggregate(`+c.args+`) { total { count } } }`, nil)
			if len(r.Errors) == 0 {
				t.Fatal("no error")
			}
			if c.code != "" {
				wantCode(t, r, c.code)
			}
		})
	}
}

func TestGlobalDomainAggregateGate(t *testing.T) {
	a := seedAggregate(t)
	r := a.post(t, a.env.User, `query { adminDomainAggregate { total { count } } }`, nil)
	wantCode(t, r, "domain_search_forbidden")
}
