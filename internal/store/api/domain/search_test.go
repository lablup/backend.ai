package domainstore_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// seedSearch creates six domains in this order, which is the order of created_at:
//
//	alpha (ready)   beta (ready)   gamma (deleted)   delta (ready)   epsilon (deleted)   zeta (purged)
//
// and gives alpha and gamma a description. alpha is updated last.
func seedSearch(t *testing.T, e *env) map[string]domain.Domain {
	t.Helper()
	out := map[string]domain.Domain{}
	for _, n := range []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"} {
		out[n] = e.create(t, n)
	}
	e.setLife(t, out["gamma"].ID, lifeDeleted)
	e.setLife(t, out["epsilon"].ID, lifeDeleted)
	e.setLife(t, out["zeta"].ID, lifePurged)
	for _, n := range []string{"gamma", "alpha"} {
		d, err := e.store.Update(e.admin, out[n].ID, domain.UpdateInput{Description: patch.Set("about " + n)})
		if err != nil {
			t.Fatal(err)
		}
		out[n] = d
	}
	return out
}

func names(items []domain.Domain) []string {
	out := make([]string, len(items))
	for i, d := range items {
		out[i] = string(d.Name)
	}
	return out
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)

	ready := &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateReady)}
	cases := []struct {
		name   string
		filter domain.Filter
		want   []string // in the default order, created_at descending
	}{
		{"no filter returns the ready domains", domain.Filter{}, []string{"delta", "beta", "alpha"}},
		{"a filter with no state returns the ready domains", domain.Filter{Name: &query.StringFilter{Contains: new("a")}}, []string{"delta", "beta", "alpha"}},
		{"state in", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateDeleted, lifecycle.StatePurging}}}, []string{"zeta", "epsilon", "gamma"}},
		{"state not equals", domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotEquals: new(lifecycle.StateReady)}}, []string{"zeta", "epsilon", "gamma"}},
		{"state not in", domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotIn: []lifecycle.State{lifecycle.StateReady}}}, []string{"zeta", "epsilon", "gamma"}},
		{"state operators apply together", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}, NotEquals: new(lifecycle.StateReady)}}, []string{"zeta", "epsilon", "gamma"}},
		{"desired state equals purged", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}, DesiredState: &query.EnumFilter[lifecycle.DesiredState]{Equals: new(lifecycle.DesiredPurged)}}, []string{"zeta"}},
		{"desired state in purged", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}, DesiredState: &query.EnumFilter[lifecycle.DesiredState]{In: []lifecycle.DesiredState{lifecycle.DesiredPurged}}}, []string{"zeta"}},
		{"desired state not equals purged keeps the domains with no request", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}, DesiredState: &query.EnumFilter[lifecycle.DesiredState]{NotEquals: new(lifecycle.DesiredPurged)}}, []string{"epsilon", "delta", "gamma", "beta", "alpha"}},
		{"desired state not in purged keeps the domains with no request", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}, DesiredState: &query.EnumFilter[lifecycle.DesiredState]{NotIn: []lifecycle.DesiredState{lifecycle.DesiredPurged}}}, []string{"epsilon", "delta", "gamma", "beta", "alpha"}},
		{"a nested state in not turns the default off", domain.Filter{Not: []domain.Filter{{State: ready}}}, []string{"zeta", "epsilon", "gamma"}},
		{"ready only", domain.Filter{State: ready}, []string{"delta", "beta", "alpha"}},
		{"deleted", domain.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}}, []string{"zeta", "epsilon", "gamma"}},
		{"deleted with a purge request", domain.Filter{
			State:        &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)},
			DesiredState: &query.EnumFilter[lifecycle.DesiredState]{Equals: new(lifecycle.DesiredPurged)},
		}, []string{"zeta"}},
		{"purge requested with no state is of the ready domains", domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{Equals: new(lifecycle.DesiredPurged)}}, []string{}},
		{"ready or deleted", domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}},
			[]string{"zeta", "epsilon", "delta", "gamma", "beta", "alpha"}},
		{"purging", domain.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StatePurging)}}, []string{}},
		{"name starts with and does not end with", domain.Filter{Name: &query.StringFilter{IStartsWith: new("a"), NotEndsWith: new("a")}}, []string{}},
		{"description not contains keeps the domains with no description", domain.Filter{Description: &query.StringFilter{NotContains: new("about")}, State: ready}, []string{"delta", "beta"}},
		{"a nested state is a condition of its own", domain.Filter{
			Or: []domain.Filter{{State: &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateDeleted)}}, {Name: &query.StringFilter{Equals: new("alpha")}}},
		}, []string{"zeta", "epsilon", "gamma", "alpha"}},
		{"a nested state with the top one", domain.Filter{
			State: ready,
			Or:    []domain.Filter{{Name: &query.StringFilter{Equals: new("gamma")}}, {Name: &query.StringFilter{Equals: new("alpha")}}},
		}, []string{"alpha"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: c.filter, Page: query.Page{Limit: new(50)}})
			if err != nil {
				t.Fatal(err)
			}
			if got := names(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != len(c.want) || res.HasNext || res.HasPrevious {
				t.Errorf("total = %d, next = %v, previous = %v, want total %d", res.Total, res.HasNext, res.HasPrevious, len(c.want))
			}
		})
	}
}

func TestSearchReturnsTheFieldsOfTheDomain(t *testing.T) {
	e := newEnv(t)
	all := seedSearch(t, e)
	res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: domain.Filter{
		State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}},
		Name:  &query.StringFilter{Equals: new("gamma")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("items = %d", len(res.Items))
	}
	got, want := res.Items[0], all["gamma"]
	if got.ID != want.ID || got.Name != want.Name || got.Description == nil || *got.Description != "about gamma" ||
		got.State != lifecycle.StateDeleted || got.DesiredState != lifecycle.NoRequest || got.IsDefault ||
		!got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if res2, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: domain.Filter{Name: &query.StringFilter{Equals: new("beta")}}}); err != nil || res2.Items[0].Description != nil {
		t.Errorf("a NULL description must be nil: %+v, %v", res2.Items, err)
	}
}

func TestSearchOrder(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	every := domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotEquals: new(lifecycle.StatePurging)}}
	order := func(f domain.OrderField, d query.Direction) []query.Order[domain.OrderField] {
		return []query.Order[domain.OrderField]{{Field: f, Direction: d}}
	}
	cases := []struct {
		name  string
		order []query.Order[domain.OrderField]
		want  []string
	}{
		{"default is created_at descending", nil, []string{"zeta", "epsilon", "delta", "gamma", "beta", "alpha"}},
		{"created_at ascending", order(domain.OrderCreatedAt, query.Asc), []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}},
		{"name ascending", order(domain.OrderName, query.Asc), []string{"alpha", "beta", "delta", "epsilon", "gamma", "zeta"}},
		{"name descending", order(domain.OrderName, query.Desc), []string{"zeta", "gamma", "epsilon", "delta", "beta", "alpha"}},
		// alpha and gamma were updated last, gamma first.
		{"updated_at descending", order(domain.OrderUpdatedAt, query.Desc), []string{"alpha", "gamma", "zeta", "epsilon", "delta", "beta"}},
		{"updated_at ascending", order(domain.OrderUpdatedAt, query.Asc), []string{"beta", "delta", "epsilon", "zeta", "gamma", "alpha"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{
				Filter: every, Order: c.order, Page: query.Page{Limit: new(50)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := names(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSearchPage(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	every := domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotEquals: new(lifecycle.StatePurging)}}
	cases := []struct {
		name     string
		page     query.Page
		filter   domain.Filter
		want     []string
		total    int
		next     bool
		previous bool
	}{
		{"middle page", query.Page{Limit: new(2), Offset: new(2)}, every, []string{"delta", "gamma"}, 6, true, true},
		{"the maximum limit", query.Page{Limit: new(100)}, every, []string{"zeta", "epsilon", "delta", "gamma", "beta", "alpha"}, 6, false, false},
		{"the count of no state is of the ready domains", query.Page{Limit: new(1)}, domain.Filter{}, []string{"delta"}, 3, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: c.filter, Page: c.page})
			if err != nil {
				t.Fatal(err)
			}
			if got := names(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("items = %v, want %v", got, c.want)
			}
			if res.Total != c.total || res.HasNext != c.next || res.HasPrevious != c.previous {
				t.Errorf("total = %d, next = %v, previous = %v, want %d, %v, %v", res.Total, res.HasNext, res.HasPrevious, c.total, c.next, c.previous)
			}
		})
	}
}

func TestSearchRejectsABadRequest(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	cases := []struct {
		name string
		in   domain.SearchInput
	}{
		{"limit over 100", domain.SearchInput{Page: query.Page{Limit: new(101)}}},
		{"empty state list", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{}}}}},
		{"empty desired state list", domain.SearchInput{Filter: domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{In: []lifecycle.DesiredState{}}}}},
		{"empty state filter", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{}}}},
		{"empty desired state filter", domain.SearchInput{Filter: domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{}}}},
		{"empty not in state list", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotIn: []lifecycle.State{}}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.store.GlobalSearch(e.admin, c.in)
			wantCode(t, err, "domain_search_bad-request")
		})
	}
}

func TestSearchIsForTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	_, err := e.store.GlobalSearch(e.user, domain.SearchInput{})
	wantCode(t, err, "domain_search_forbidden")
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := &env{pool: dbtest.ReadOnly(t), rec: &recorder{}}
	e.buildStore(t, db.NewPools(e.pool, nil, nil, ""), rbacstore.NewReader())
	spec, orders := domainstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestSkippedPartsAreNotRead(t *testing.T) {
	e := newEnv(t)
	seedSearch(t, e)
	page := query.Page{Limit: new(2), Offset: new(1)}
	full, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Page: page})
	if err != nil {
		t.Fatal(err)
	}
	if full.Total != 3 || len(full.Items) != 2 {
		t.Fatalf("full = %+v, want 3 ready domains and a page of 2", full)
	}

	total, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Page: page, Skip: query.Skip{Items: true}})
	if err != nil {
		t.Fatal(err)
	}
	if total.Total != 3 || len(total.Items) != 0 {
		t.Errorf("total only = %+v, want the count and no item", total)
	}
	items, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Page: page, Skip: query.Skip{Total: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(items.Items), names(full.Items)) || items.Total != 0 {
		t.Errorf("items only = %+v, want the rows of %+v and no count", items, full)
	}
}
