package domainstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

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
	all := seedSearch(t, e)
	id := func(n string) uuid.UUID { return all[n].ID.UUID() }
	at := all["delta"].CreatedAt

	ready := &query.EnumFilter[lifecycle.State]{Equals: new(lifecycle.StateReady)}
	anyState := &query.EnumFilter[lifecycle.State]{NotEquals: new(lifecycle.StatePurging)}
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
		{"name contains", domain.Filter{Name: &query.StringFilter{Contains: new("lt")}}, []string{"delta"}},
		{"name contains ignoring case", domain.Filter{Name: &query.StringFilter{IContains: new("BETA")}}, []string{"beta"}},
		{"name contains is case sensitive", domain.Filter{Name: &query.StringFilter{Contains: new("BETA")}}, []string{}},
		{"name equals", domain.Filter{Name: &query.StringFilter{Equals: new("alpha")}}, []string{"alpha"}},
		{"name starts with and does not end with", domain.Filter{Name: &query.StringFilter{IStartsWith: new("a"), NotEndsWith: new("a")}}, []string{}},
		{"description contains", domain.Filter{Description: &query.StringFilter{Contains: new("about")}, State: ready}, []string{"alpha"}},
		{"description not equals keeps the domains with no description", domain.Filter{Description: &query.StringFilter{NotEquals: new("about alpha")}, State: ready}, []string{"delta", "beta"}},
		{"description not contains keeps the domains with no description", domain.Filter{Description: &query.StringFilter{NotContains: new("about")}, State: ready}, []string{"delta", "beta"}},
		{"entity id equals", domain.Filter{EntityID: &query.UUIDFilter{Equals: new(id("beta"))}}, []string{"beta"}},
		{"entity id in", domain.Filter{State: anyState, EntityID: &query.UUIDFilter{In: []uuid.UUID{id("beta"), id("delta"), id("gamma")}}}, []string{"delta", "gamma", "beta"}},
		{"entity id not equals", domain.Filter{State: anyState, EntityID: &query.UUIDFilter{NotEquals: new(id("beta"))}}, []string{"zeta", "epsilon", "delta", "gamma", "alpha"}},
		{"entity id not in", domain.Filter{State: anyState, EntityID: &query.UUIDFilter{NotIn: []uuid.UUID{id("beta"), id("delta")}}}, []string{"zeta", "epsilon", "gamma", "alpha"}},
		{"created before", domain.Filter{State: anyState, CreatedAt: &query.TimeFilter{Before: &at}}, []string{"gamma", "beta", "alpha"}},
		{"created after", domain.Filter{CreatedAt: &query.TimeFilter{After: &at}, State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{lifecycle.StateReady, lifecycle.StateDeleted}}}, []string{"zeta", "epsilon"}},
		{"created equals", domain.Filter{CreatedAt: &query.TimeFilter{Equals: &at}}, []string{"delta"}},
		{"updated after the last update", domain.Filter{UpdatedAt: &query.TimeFilter{After: new(all["delta"].UpdatedAt)}, State: ready}, []string{"alpha"}},
		{"conditions apply together", domain.Filter{State: anyState, Name: &query.StringFilter{IContains: new("a")}, CreatedAt: &query.TimeFilter{Before: &at}}, []string{"gamma", "beta", "alpha"}},
		{"and", domain.Filter{And: []domain.Filter{
			{Name: &query.StringFilter{Contains: new("a")}}, {Name: &query.StringFilter{Contains: new("l")}},
		}}, []string{"delta", "alpha"}},
		{"or", domain.Filter{Or: []domain.Filter{
			{Name: &query.StringFilter{Equals: new("alpha")}}, {Name: &query.StringFilter{Equals: new("delta")}},
		}}, []string{"delta", "alpha"}},
		{"not is none of", domain.Filter{State: anyState, Not: []domain.Filter{
			{Name: &query.StringFilter{Equals: new("alpha")}}, {Name: &query.StringFilter{Equals: new("delta")}},
		}}, []string{"zeta", "epsilon", "gamma", "beta"}},
		{"nested", domain.Filter{
			Or:  []domain.Filter{{Name: &query.StringFilter{Contains: new("a")}}, {Name: &query.StringFilter{Contains: new("e")}}},
			Not: []domain.Filter{{Not: []domain.Filter{{Name: &query.StringFilter{Equals: new("delta")}}}}},
		}, []string{"delta"}},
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
		{"the first key first", []query.Order[domain.OrderField]{
			{Field: domain.OrderUpdatedAt, Direction: query.Desc}, {Field: domain.OrderName, Direction: query.Asc},
		}, []string{"alpha", "gamma", "zeta", "epsilon", "delta", "beta"}},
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
		{"first page", query.Page{Limit: new(2)}, every, []string{"zeta", "epsilon"}, 6, true, false},
		{"middle page", query.Page{Limit: new(2), Offset: new(2)}, every, []string{"delta", "gamma"}, 6, true, true},
		{"last page", query.Page{Limit: new(2), Offset: new(4)}, every, []string{"beta", "alpha"}, 6, false, true},
		{"a partial last page", query.Page{Limit: new(4), Offset: new(4)}, every, []string{"beta", "alpha"}, 6, false, true},
		{"the offset is past the end", query.Page{Limit: new(2), Offset: new(10)}, every, []string{}, 6, false, true},
		{"the default limit is 10", query.Page{}, every, []string{"zeta", "epsilon", "delta", "gamma", "beta", "alpha"}, 6, false, false},
		{"limit zero reads no row and counts", query.Page{Limit: new(0)}, every, []string{}, 6, true, false},
		{"the maximum limit", query.Page{Limit: new(100)}, every, []string{"zeta", "epsilon", "delta", "gamma", "beta", "alpha"}, 6, false, false},
		{"no match", query.Page{}, domain.Filter{Name: &query.StringFilter{Equals: new("none")}}, []string{}, 0, false, false},
		{"the count covers every state", query.Page{Limit: new(1)}, every, []string{"zeta"}, 6, true, false},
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
		{"negative limit", domain.SearchInput{Page: query.Page{Limit: new(-1)}}},
		{"negative offset", domain.SearchInput{Page: query.Page{Offset: new(-1)}}},
		{"empty order", domain.SearchInput{Order: []query.Order[domain.OrderField]{}}},
		{"an order field twice", domain.SearchInput{Order: []query.Order[domain.OrderField]{{Field: domain.OrderName}, {Field: domain.OrderName, Direction: query.Desc}}}},
		{"an unknown order field", domain.SearchInput{Order: []query.Order[domain.OrderField]{{Field: 99}}}},
		{"empty entity id list", domain.SearchInput{Filter: domain.Filter{EntityID: &query.UUIDFilter{In: []uuid.UUID{}}}}},
		{"empty state list", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{In: []lifecycle.State{}}}}},
		{"empty desired state list", domain.SearchInput{Filter: domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{In: []lifecycle.DesiredState{}}}}},
		{"empty state filter", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{}}}},
		{"empty desired state filter", domain.SearchInput{Filter: domain.Filter{DesiredState: &query.EnumFilter[lifecycle.DesiredState]{}}}},
		{"empty not in state list", domain.SearchInput{Filter: domain.Filter{State: &query.EnumFilter[lifecycle.State]{NotIn: []lifecycle.State{}}}}},
		{"empty string filter", domain.SearchInput{Filter: domain.Filter{Name: &query.StringFilter{}}}},
		{"empty time filter", domain.SearchInput{Filter: domain.Filter{CreatedAt: &query.TimeFilter{}}}},
		{"empty or", domain.SearchInput{Filter: domain.Filter{Or: []domain.Filter{}}}},
		{"empty nested filter in or", domain.SearchInput{Filter: domain.Filter{Or: []domain.Filter{{}}}}},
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
	_, err = e.store.GlobalSearch(t.Context(), domain.SearchInput{})
	wantCode(t, err, "domain_search_unauthorized")
}

// A search that finds nothing is not an error, and a search never changes a row.
func TestSearchDoesNotWrite(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "only")
	before := e.stored(t, d.ID)
	if _, err := e.store.GlobalSearch(e.admin, domain.SearchInput{}); err != nil {
		t.Fatal(err)
	}
	if st := e.stored(t, d.ID); st != before {
		t.Errorf("stored = %+v, want %+v", st, before)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := &env{pool: dbtest.ReadOnly(t), rec: &recorder{}}
	e.buildStore(t, db.NewPools(e.pool, nil, nil, ""), rbacstore.NewReader())
	spec, orders := domainstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// A search and a get record no audit entry, whether they succeed or the gate refuses them.
func TestReadsRecordNoAudit(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "only")
	before := len(e.audits(t))
	if _, err := e.store.Get(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.GlobalSearch(e.admin, domain.SearchInput{}); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.Get(e.user, d.ID)
	wantCode(t, err, "domain_read_forbidden")
	_, err = e.store.GlobalSearch(e.user, domain.SearchInput{})
	wantCode(t, err, "domain_search_forbidden")
	_, err = e.store.GlobalSearch(e.admin, domain.SearchInput{Page: query.Page{Limit: new(101)}})
	wantCode(t, err, "domain_search_bad-request")
	if n := len(e.audits(t)); n != before {
		t.Errorf("audit rows = %d, want %d: a read records none", n, before)
	}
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
	none, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Page: page, Skip: query.Skip{Total: true, Items: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Items) != 0 || none.Total != 0 {
		t.Errorf("neither = %+v, want empty", none)
	}
}
