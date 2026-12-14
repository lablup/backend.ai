package domainstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func anyState() domain.Filter {
	return domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotEquals: new(lifecycle.StatePurging)}}
}

func stateGroup(f domain.GroupField) query.Group[domain.GroupField] {
	return query.Group[domain.GroupField]{Field: f}
}

func dayGroup(f domain.GroupField, tz string) query.Group[domain.GroupField] {
	day := query.Day
	return query.Group[domain.GroupField]{Field: f, Interval: &day, Timezone: &tz}
}

func TestGlobalAggregateTotalEqualsTheTotalOfTheSearch(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	filters := map[string]domain.Filter{
		"no filter: the ready domains":  {},
		"every state but purging":       anyState(),
		"a name filter":                 {Name: &query.StringFilter{StartsWith: new("a")}},
		"a filter nested in an or":      {Or: []domain.Filter{{Name: &query.StringFilter{Equals: new("alpha")}}, anyState()}},
		"a filter that matches nothing": {Name: &query.StringFilter{Equals: new("nothing")}},
	}
	for name, f := range filters {
		t.Run(name, func(t *testing.T) {
			found, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: f, Page: query.Page{Limit: new(1)}})
			if err != nil {
				t.Fatal(err)
			}
			agg, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			if agg.Total.Count != found.Total {
				t.Errorf("aggregate total = %d, search total = %d", agg.Total.Count, found.Total)
			}
			if len(agg.Groups) != 0 {
				t.Errorf("groups = %d, want none without a group field", len(agg.Groups))
			}
		})
	}
}

func TestGlobalAggregateValues(t *testing.T) {
	e := newEnv(t)
	all := seedSearch(t, e)
	res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{Filter: anyState()})
	if err != nil {
		t.Fatal(err)
	}
	created, updated, isDefault := res.Total.Times[domain.MeasureCreatedAt], res.Total.Times[domain.MeasureUpdatedAt], res.Total.Bools[0]
	if res.Total.Count != 6 || created.Count != 6 || !created.Min.Equal(all["alpha"].CreatedAt) || !created.Max.Equal(all["zeta"].CreatedAt) {
		t.Errorf("created_at value = %+v of %d rows", created, res.Total.Count)
	}
	if updated.Count != 6 || updated.Max == nil {
		t.Errorf("updated_at value = %+v", updated)
	}
	if isDefault.Count != 6 || isDefault.TrueCount+isDefault.FalseCount != 6 {
		t.Errorf("is_default value = %+v", isDefault)
	}
}

func TestGlobalAggregateGroupsByState(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{Filter: anyState(), GroupBy: []query.Group[domain.GroupField]{stateGroup(domain.GroupState)}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total.Count != 6 || len(res.Groups) != 2 {
		t.Fatalf("result = %+v", res)
	}
	if *res.Groups[0].Keys[0].Text != "deleted" || res.Groups[0].Values.Count != 3 || *res.Groups[1].Keys[0].Text != "ready" || res.Groups[1].Values.Count != 3 {
		t.Errorf("groups = %+v", res.Groups)
	}

	t.Run("the default filter leaves the ready group only", func(t *testing.T) {
		res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{GroupBy: []query.Group[domain.GroupField]{stateGroup(domain.GroupState)}})
		if err != nil || res.Total.Count != 3 || len(res.Groups) != 1 {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
	t.Run("a group by the desired state has a NULL key for no request", func(t *testing.T) {
		res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{Filter: anyState(), GroupBy: []query.Group[domain.GroupField]{stateGroup(domain.GroupDesiredState)}})
		if err != nil || len(res.Groups) != 2 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		if k := res.Groups[1].Keys[0]; k.Text != nil || res.Groups[1].Values.Count != 5 {
			t.Errorf("NULL group = %+v, want the NULL key last with 5 domains", res.Groups[1])
		}
	})
	t.Run("order by the count, the keys break a tie, and a limit cuts the groups", func(t *testing.T) {
		res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{
			Filter:  anyState(),
			GroupBy: []query.Group[domain.GroupField]{stateGroup(domain.GroupState)},
			Order:   []query.Order[domain.AggregatePart]{{Field: domain.PartCount, Direction: query.Desc}},
			Limit:   new(1),
		})
		if err != nil || res.Total.Count != 6 || len(res.Groups) != 1 || *res.Groups[0].Keys[0].Text != "deleted" {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
}

func TestGlobalAggregateGroupsByTime(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{
		Filter:  anyState(),
		GroupBy: []query.Group[domain.GroupField]{dayGroup(domain.GroupCreatedAt, "Asia/Seoul")},
	})
	if err != nil || res.Total.Count != 6 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	var sum int
	for _, g := range res.Groups {
		if g.Keys[0].Time == nil {
			t.Errorf("group = %+v, want a bucket", g)
		}
		sum += g.Values.Count
	}
	if sum != 6 {
		t.Errorf("the groups hold %d domains, want 6", sum)
	}
}

func TestGlobalAggregateRejectsABadGroup(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	day := query.Day
	zone := "UTC"
	cases := map[string][]query.Group[domain.GroupField]{
		"a time field with no interval":      {{Field: domain.GroupCreatedAt, Timezone: &zone}},
		"a time field with no time zone":     {{Field: domain.GroupCreatedAt, Interval: &day}},
		"an enum field with an interval":     {{Field: domain.GroupState, Interval: &day, Timezone: &zone}},
		"an unknown time zone":               {dayGroup(domain.GroupCreatedAt, "Mars/Base")},
		"an unknown field":                   {{Field: domain.GroupField(9)}},
		"more fields than the aggregate has": {stateGroup(domain.GroupState), stateGroup(domain.GroupDesiredState), dayGroup(domain.GroupCreatedAt, "UTC")},
	}
	for name, groups := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{GroupBy: groups})
			wantCode(t, err, "domain_search_bad-request")
		})
	}
}

func TestGlobalAggregateOrder(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	group := []query.Group[domain.GroupField]{stateGroup(domain.GroupState)}
	read := func(order ...query.Order[domain.AggregatePart]) (string, error) {
		res, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{Filter: anyState(), GroupBy: group, Order: order})
		if err != nil {
			return "", err
		}
		return *res.Groups[0].Keys[0].Text, nil
	}
	for name, c := range map[string]struct {
		part domain.AggregatePart
		dir  query.Direction
		want string
	}{
		"the key descending":                {domain.PartState, query.Desc, "ready"},
		"the key ascending":                 {domain.PartState, query.Asc, "deleted"},
		"the latest creation first":         {domain.PartCreatedAtMax, query.Desc, "deleted"},
		"the earliest creation first":       {domain.PartCreatedAtMin, query.Asc, "ready"},
		"the latest update first":           {domain.PartUpdatedAtMax, query.Desc, "ready"},
		"the earliest update first":         {domain.PartUpdatedAtMin, query.Asc, "ready"},
		"the count, the key breaks the tie": {domain.PartCount, query.Desc, "deleted"},
		"the number of default domains":     {domain.PartIsDefaultTrueCount, query.Desc, "deleted"},
		"the number of not default domains": {domain.PartIsDefaultFalseCount, query.Asc, "deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := read(query.Order[domain.AggregatePart]{Field: c.part, Direction: c.dir})
			if err != nil || got != c.want {
				t.Errorf("first group = %q, %v; want %q", got, err, c.want)
			}
		})
	}
	t.Run("a key that is not in groupBy is rejected", func(t *testing.T) {
		_, err := read(query.Order[domain.AggregatePart]{Field: domain.PartCreatedAt})
		wantCode(t, err, "domain_search_bad-request")
	})
	t.Run("an empty order and an unknown part are rejected", func(t *testing.T) {
		_, err := e.store.GlobalAggregate(e.admin, domain.AggregateInput{GroupBy: group, Order: []query.Order[domain.AggregatePart]{}})
		wantCode(t, err, "domain_search_bad-request")
		_, err = read(query.Order[domain.AggregatePart]{Field: domain.AggregatePart(99)})
		wantCode(t, err, "domain_search_bad-request")
	})
}

func TestGlobalAggregateGate(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	if res, err := e.store.GlobalAggregate(userCtx(rbac.Monitor), domain.AggregateInput{}); err != nil || res.Total.Count != 3 {
		t.Errorf("monitor = %+v, %v", res, err)
	}
	_, err := e.store.GlobalAggregate(e.user, domain.AggregateInput{})
	wantCode(t, err, "domain_search_forbidden")
	_, err = e.store.GlobalAggregate(t.Context(), domain.AggregateInput{})
	wantCode(t, err, "domain_search_unauthorized")
}
