package domainstore_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// relationFixture relates three domains and three registries:
//
//	d1: a b c    d2: a c    d3: (none)
type relationFixture struct {
	d1, d2, d3 domain.Domain
	a, b, c    entity.ContainerRegistryNamespaceID
}

func seedRelations(t *testing.T, e *env) relationFixture {
	t.Helper()
	f := relationFixture{d1: e.create(t, "d1"), d2: e.create(t, "d2"), d3: e.create(t, "d3")}
	f.a, f.b, f.c = e.registry(t, "a"), e.registry(t, "b"), e.registry(t, "c")
	e.seed(t, rel(f.d1, f.a), rel(f.d1, f.b), rel(f.d1, f.c), rel(f.d2, f.a), rel(f.d2, f.c))
	return f
}

func registriesOf(items []domain.RegistryRelation) []entity.ContainerRegistryNamespaceID {
	out := make([]entity.ContainerRegistryNamespaceID, len(items))
	for i, r := range items {
		out[i] = r.RegistryID
	}
	return out
}

func sortedRegistries(ids ...entity.ContainerRegistryNamespaceID) []entity.ContainerRegistryNamespaceID {
	slices.SortFunc(ids, func(a, b entity.ContainerRegistryNamespaceID) int { return strings.Compare(a.String(), b.String()) })
	return ids
}

func uuidIs(id interface{ UUID() uuid.UUID }) *query.UUIDFilter {
	u := id.UUID()
	return &query.UUIDFilter{Equals: &u}
}

func TestGlobalSearchRegistries(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	all := sortedPairs([]domain.RegistryRelation{rel(f.d1, f.a), rel(f.d1, f.b), rel(f.d1, f.c), rel(f.d2, f.a), rel(f.d2, f.c)})

	search := func(in domain.RegistrySearchInput) query.Result[domain.RegistryRelation] {
		t.Helper()
		res, err := e.store.Registries().GlobalSearch(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	t.Run("every relation in the order of the domain and the registry", func(t *testing.T) {
		res := search(domain.RegistrySearchInput{})
		wantPairs(t, "items", res.Items, all...)
		if res.Total != 5 || res.HasNext || res.HasPrevious {
			t.Errorf("total = %d, next = %v, previous = %v", res.Total, res.HasNext, res.HasPrevious)
		}
	})
	t.Run("filter by the domain", func(t *testing.T) {
		res := search(domain.RegistrySearchInput{Filter: domain.RegistryFilter{DomainID: uuidIs(f.d2.ID)}})
		wantPairs(t, "items", res.Items, rel(f.d2, f.a), rel(f.d2, f.c))
		if res.Total != 2 {
			t.Errorf("total = %d, want 2", res.Total)
		}
	})
	t.Run("filter by the registry and the operators of a UUID filter", func(t *testing.T) {
		in := func(ids ...entity.ContainerRegistryNamespaceID) *query.UUIDFilter {
			out := &query.UUIDFilter{}
			for _, id := range ids {
				out.In = append(out.In, id.UUID())
			}
			return out
		}
		wantPairs(t, "equals", search(domain.RegistrySearchInput{Filter: domain.RegistryFilter{RegistryID: uuidIs(f.b)}}).Items, rel(f.d1, f.b))
		wantPairs(t, "in", search(domain.RegistrySearchInput{Filter: domain.RegistryFilter{RegistryID: in(f.b, f.c), DomainID: uuidIs(f.d1.ID)}}).Items,
			sortedPairs([]domain.RegistryRelation{rel(f.d1, f.b), rel(f.d1, f.c)})...)
		notIn := &query.UUIDFilter{NotIn: []uuid.UUID{f.a.UUID(), f.c.UUID()}}
		wantPairs(t, "not in", search(domain.RegistrySearchInput{Filter: domain.RegistryFilter{RegistryID: notIn}}).Items, rel(f.d1, f.b))
		notEquals := &query.UUIDFilter{NotEquals: new(f.a.UUID())}
		wantPairs(t, "not equals", search(domain.RegistrySearchInput{Filter: domain.RegistryFilter{RegistryID: notEquals, DomainID: uuidIs(f.d2.ID)}}).Items, rel(f.d2, f.c))
	})
	t.Run("and, or, not", func(t *testing.T) {
		or := domain.RegistryFilter{Or: []domain.RegistryFilter{{DomainID: uuidIs(f.d2.ID)}, {RegistryID: uuidIs(f.b)}}}
		wantPairs(t, "or", search(domain.RegistrySearchInput{Filter: or}).Items, sortedPairs([]domain.RegistryRelation{rel(f.d1, f.b), rel(f.d2, f.a), rel(f.d2, f.c)})...)
		and := domain.RegistryFilter{And: []domain.RegistryFilter{{DomainID: uuidIs(f.d1.ID)}, {RegistryID: uuidIs(f.c)}}}
		wantPairs(t, "and", search(domain.RegistrySearchInput{Filter: and}).Items, rel(f.d1, f.c))
		not := domain.RegistryFilter{Not: []domain.RegistryFilter{{DomainID: uuidIs(f.d1.ID)}}}
		wantPairs(t, "not", search(domain.RegistrySearchInput{Filter: not}).Items, rel(f.d2, f.a), rel(f.d2, f.c))
	})
	t.Run("paging keeps the total of the filter", func(t *testing.T) {
		res := search(domain.RegistrySearchInput{Page: query.Page{Limit: new(2), Offset: new(1)}})
		wantPairs(t, "items", res.Items, all[1], all[2])
		if res.Total != 5 || !res.HasNext || !res.HasPrevious {
			t.Errorf("total = %d, next = %v, previous = %v, want 5 true true", res.Total, res.HasNext, res.HasPrevious)
		}
	})
	t.Run("the selection leaves out the rows or the count", func(t *testing.T) {
		counted := search(domain.RegistrySearchInput{Page: query.Page{Limit: new(2)}, Skip: query.Skip{Items: true}})
		if len(counted.Items) != 0 || counted.Total != 5 || !counted.HasNext {
			t.Errorf("count only = %+v", counted)
		}
		rows := search(domain.RegistrySearchInput{Page: query.Page{Limit: new(2)}, Skip: query.Skip{Total: true}})
		wantPairs(t, "rows only", rows.Items, all[0], all[1])
	})
	t.Run("a limit over the maximum and an empty or-list are bad requests", func(t *testing.T) {
		_, err := e.store.Registries().GlobalSearch(e.admin, domain.RegistrySearchInput{Page: query.Page{Limit: new(1000)}})
		wantCode(t, err, "domain_search_bad-request")
		_, err = e.store.Registries().GlobalSearch(e.admin, domain.RegistrySearchInput{Filter: domain.RegistryFilter{Or: []domain.RegistryFilter{}}})
		wantCode(t, err, "domain_search_bad-request")
	})
	t.Run("only a superadmin may search", func(t *testing.T) {
		_, err := e.store.Registries().GlobalSearch(e.user, domain.RegistrySearchInput{})
		wantCode(t, err, "domain_search_forbidden")
		_, err = e.store.Registries().GlobalSearch(t.Context(), domain.RegistrySearchInput{})
		wantCode(t, err, "domain_search_unauthorized")
	})
}

func TestListRegistries(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	list := func(in domain.RegistryListInput) map[entity.DomainID]query.Result[domain.RegistryRelation] {
		t.Helper()
		res, err := e.store.Registries().List(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("failed = %+v", res.Failed)
		}
		out := map[entity.DomainID]query.Result[domain.RegistryRelation]{}
		for _, l := range res.Successes {
			out[l.DomainID] = l.Page
		}
		return out
	}
	domains := []entity.DomainID{f.d1.ID, f.d2.ID, f.d3.ID}

	t.Run("a page for each domain, the registries in order", func(t *testing.T) {
		res := list(domain.RegistryListInput{Domains: domains})
		if got := registriesOf(res[f.d1.ID].Items); !slices.Equal(got, sortedRegistries(f.a, f.b, f.c)) {
			t.Errorf("d1 = %v", got)
		}
		if got := registriesOf(res[f.d2.ID].Items); !slices.Equal(got, sortedRegistries(f.a, f.c)) {
			t.Errorf("d2 = %v", got)
		}
		if d3 := res[f.d3.ID]; len(d3.Items) != 0 || d3.Total != 0 || d3.Items == nil {
			t.Errorf("d3 = %+v, want an empty page", d3)
		}
		if res[f.d1.ID].Total != 3 || res[f.d2.ID].Total != 2 {
			t.Errorf("totals = %d, %d, want 3, 2", res[f.d1.ID].Total, res[f.d2.ID].Total)
		}
	})
	t.Run("the result is in the order of the domains", func(t *testing.T) {
		res, err := e.store.Registries().List(e.admin, domain.RegistryListInput{Domains: []entity.DomainID{f.d3.ID, f.d1.ID, f.d2.ID}})
		if err != nil {
			t.Fatal(err)
		}
		var got []entity.DomainID
		for _, l := range res.Successes {
			got = append(got, l.DomainID)
		}
		if !slices.Equal(got, []entity.DomainID{f.d3.ID, f.d1.ID, f.d2.ID}) {
			t.Errorf("order = %v", got)
		}
	})
	t.Run("the page of each domain on its own", func(t *testing.T) {
		res := list(domain.RegistryListInput{Domains: domains, Page: query.Page{Limit: new(2)}})
		d1, d2 := res[f.d1.ID], res[f.d2.ID]
		if len(d1.Items) != 2 || !d1.HasNext || d1.Total != 3 {
			t.Errorf("d1 = %+v, want 2 items, next, total 3", d1)
		}
		if len(d2.Items) != 2 || d2.HasNext || d2.Total != 2 {
			t.Errorf("d2 = %+v, want 2 items, no next, total 2", d2)
		}
		second := list(domain.RegistryListInput{Domains: domains, Page: query.Page{Limit: new(2), Offset: new(2)}})
		if got := registriesOf(second[f.d1.ID].Items); !slices.Equal(got, sortedRegistries(f.a, f.b, f.c)[2:]) {
			t.Errorf("d1 second page = %v", got)
		}
		if d2 := second[f.d2.ID]; len(d2.Items) != 0 || d2.Total != 2 || !d2.HasPrevious {
			t.Errorf("d2 second page = %+v, want no item, total 2", d2)
		}
	})
	t.Run("the filter applies to each domain and to its total", func(t *testing.T) {
		res := list(domain.RegistryListInput{Domains: domains, Filter: domain.RegistryFilter{RegistryID: uuidIs(f.c)}})
		if got := registriesOf(res[f.d1.ID].Items); !slices.Equal(got, []entity.ContainerRegistryNamespaceID{f.c}) || res[f.d1.ID].Total != 1 {
			t.Errorf("d1 = %+v", res[f.d1.ID])
		}
		if got := registriesOf(res[f.d2.ID].Items); !slices.Equal(got, []entity.ContainerRegistryNamespaceID{f.c}) || res[f.d2.ID].Total != 1 {
			t.Errorf("d2 = %+v", res[f.d2.ID])
		}
	})
	t.Run("the selection leaves out the rows or the count", func(t *testing.T) {
		counts := list(domain.RegistryListInput{Domains: domains, Skip: query.Skip{Items: true}})
		if len(counts[f.d1.ID].Items) != 0 || counts[f.d1.ID].Total != 3 || counts[f.d2.ID].Total != 2 {
			t.Errorf("count only = %+v", counts)
		}
		rows := list(domain.RegistryListInput{Domains: domains, Skip: query.Skip{Total: true}})
		if len(rows[f.d1.ID].Items) != 3 || rows[f.d1.ID].Total != 0 {
			t.Errorf("rows only = %+v", rows[f.d1.ID])
		}
	})
	t.Run("a domain named twice and an empty list", func(t *testing.T) {
		_, err := e.store.Registries().List(e.admin, domain.RegistryListInput{Domains: []entity.DomainID{f.d1.ID, f.d1.ID}})
		wantCode(t, err, "domain_search_bad-request")
		res, err := e.store.Registries().List(e.admin, domain.RegistryListInput{})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Errorf("no domain = %+v, %v", res, err)
		}
	})
	t.Run("a caller without the permission has every domain in failed", func(t *testing.T) {
		res, err := e.store.Registries().List(e.user, domain.RegistryListInput{Domains: domains})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Successes) != 0 || len(res.Failed) != 3 {
			t.Fatalf("result = %+v", res)
		}
		for _, f := range res.Failed {
			wantCode(t, f.Err, "domain_search_forbidden")
		}
		_, err = e.store.Registries().List(t.Context(), domain.RegistryListInput{Domains: domains})
		wantCode(t, err, "domain_search_unauthorized")
	})
}

// A registry the caller may not read is left out before the page is cut, and the total does
// not count it.
func TestListRegistriesHidesTheRowsOfAnUnreadableRegistry(t *testing.T) {
	e, reader := partialEnv(t)
	f := seedRelations(t, e)
	for _, id := range []entity.RuntimeID{f.d1.ID.Runtime(), f.d2.ID.Runtime(), f.a.Runtime(), f.c.Runtime()} {
		reader[id] = rbac.PermissionRead
	}
	// The caller reads the domains d1 and d2 and the registries a and c, not the registry b nor d3.
	res, err := e.store.Registries().List(e.user, domain.RegistryListInput{
		Domains: []entity.DomainID{f.d1.ID, f.d2.ID, f.d3.ID}, Page: query.Page{Limit: new(2)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || len(res.Failed) != 1 || res.Failed[0].ID != f.d3.ID {
		t.Fatalf("result = %+v, want d1 and d2 and d3 failed", res)
	}
	wantCode(t, res.Failed[0].Err, "domain_search_forbidden")
	d1, d2 := res.Successes[0].Page, res.Successes[1].Page
	if got := registriesOf(d1.Items); !slices.Equal(got, sortedRegistries(f.a, f.c)) || d1.Total != 2 || d1.HasNext {
		t.Errorf("d1 = %+v, want the registries a and c, total 2, no next page", d1)
	}
	if got := registriesOf(d2.Items); !slices.Equal(got, sortedRegistries(f.a, f.c)) || d2.Total != 2 {
		t.Errorf("d2 = %+v", d2)
	}
	t.Run("an unreadable domain hides all its relations", func(t *testing.T) {
		delete(reader, f.d2.ID.Runtime())
		res, err := e.store.Registries().List(e.user, domain.RegistryListInput{Domains: []entity.DomainID{f.d1.ID, f.d2.ID}})
		if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || res.Failed[0].ID != f.d2.ID {
			t.Fatalf("result = %+v, %v", res, err)
		}
	})
}

// queryTracer keeps the text of every statement a pool sends.
type queryTracer struct {
	mu  sync.Mutex
	sql []string
}

func (q *queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.sql = append(q.sql, d.SQL)
	return ctx
}

func (*queryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// reads returns the statements that read the table of the relations.
func (q *queryTracer) reads() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []string
	for _, s := range q.sql {
		if strings.Contains(s, "domain_container_registry_relations") {
			out = append(out, s)
		}
	}
	return out
}

// tracedStore is a store on the database of e whose pool records every statement.
func tracedStore(t *testing.T, e *env, reader rbacstore.PermissionReader) (*domainstore.Store, *queryTracer) {
	t.Helper()
	tr := &queryTracer{}
	cfg := e.pool.Config().Copy()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := domainstore.New(domainstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(reader, singletons), Audit: &recorder{},
		Graph: graph.New(), History: history.New(), Positions: writepos.New(), Wakeup: e.wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, tr
}

// The relations of any number of domains are one read of the table.
func TestListRegistriesIsOneReadForAllTheDomains(t *testing.T) {
	e := newEnv(t)
	var domains []entity.DomainID
	reg := e.registry(t, "shared")
	for i := range 12 {
		d := e.create(t, "d"+strings.Repeat("x", i+1))
		e.seed(t, rel(d, reg))
		domains = append(domains, d.ID)
	}
	t.Run("a superadmin: one statement", func(t *testing.T) {
		store, tr := tracedStore(t, e, rbacstore.NewReader())
		res, err := store.Registries().List(e.admin, domain.RegistryListInput{Domains: domains, Page: query.Page{Limit: new(1)}})
		if err != nil || len(res.Successes) != 12 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		if got := tr.reads(); len(got) != 1 {
			t.Errorf("statements on the relations = %d, want 1: %q", len(got), got)
		}
	})
	t.Run("another caller: one to find the registries and one to read the pages", func(t *testing.T) {
		reader := fixedReader{reg.Runtime(): rbac.PermissionRead}
		for _, id := range domains {
			reader[id.Runtime()] = rbac.PermissionRead
		}
		store, tr := tracedStore(t, e, reader)
		res, err := store.Registries().List(e.user, domain.RegistryListInput{Domains: domains, Page: query.Page{Limit: new(1)}})
		if err != nil || len(res.Successes) != 12 {
			t.Fatalf("result = %+v, %v", res, err)
		}
		if got := tr.reads(); len(got) != 2 {
			t.Errorf("statements on the relations = %d, want 2: %q", len(got), got)
		}
	})
}

func TestSearchDomainsByTheRelationsToRegistries(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	// d1: a b c, d2: a c, d3: none. Every domain is ready.
	byName := func(filter domain.Filter) []string {
		t.Helper()
		res, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: filter, Order: []query.Order[domain.OrderField]{{Field: domain.OrderName, Direction: query.Asc}}})
		if err != nil {
			t.Fatal(err)
		}
		return names(res.Items)
	}
	only := func(id entity.ContainerRegistryNamespaceID) *domain.RegistryFilter {
		return &domain.RegistryFilter{RegistryID: uuidIs(id)}
	}
	relation := func(r domain.RegistryRelationFilter) domain.Filter {
		return domain.Filter{ContainerRegistries: &r}
	}
	cases := []struct {
		name   string
		filter domain.Filter
		want   []string
	}{
		{"some", relation(domain.RegistryRelationFilter{Some: only(f.b)}), []string{"d1"}},
		{"some matches a domain with any matching relation", relation(domain.RegistryRelationFilter{Some: only(f.c)}), []string{"d1", "d2"}},
		{"some with the conditions of one relation", relation(domain.RegistryRelationFilter{Some: &domain.RegistryFilter{RegistryID: uuidIs(f.b), DomainID: uuidIs(f.d2.ID)}}), []string{}},
		{"none", relation(domain.RegistryRelationFilter{None: only(f.b)}), []string{"d2", "d3"}},
		{"every keeps the domains whose relations all match and the domains with none", relation(domain.RegistryRelationFilter{Every: only(f.a)}), []string{"d3"}},
		{"every of a filter all the relations of d2 match", relation(domain.RegistryRelationFilter{Every: &domain.RegistryFilter{RegistryID: &query.UUIDFilter{In: []uuid.UUID{f.a.UUID(), f.c.UUID()}}}}), []string{"d2", "d3"}},
		{"exists true", relation(domain.RegistryRelationFilter{Exists: new(true)}), []string{"d1", "d2"}},
		{"exists false", relation(domain.RegistryRelationFilter{Exists: new(false)}), []string{"d3"}},
		{"operators apply together", relation(domain.RegistryRelationFilter{Some: only(f.a), None: only(f.b)}), []string{"d2"}},
		{"with the fields of the domain", domain.Filter{
			Name:                &query.StringFilter{Equals: new("d1")},
			ContainerRegistries: &domain.RegistryRelationFilter{Some: only(f.a)},
		}, []string{"d1"}},
		{"in or and not", domain.Filter{
			Or: []domain.Filter{relation(domain.RegistryRelationFilter{Some: only(f.b)}), relation(domain.RegistryRelationFilter{Exists: new(false)})},
		}, []string{"d1", "d3"}},
		{"not some", domain.Filter{Not: []domain.Filter{relation(domain.RegistryRelationFilter{Some: only(f.b)})}}, []string{"d2", "d3"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := byName(c.filter); !slices.Equal(got, c.want) {
				t.Errorf("domains = %v, want %v", got, c.want)
			}
		})
	}
	t.Run("a matching mode with no condition is a bad request", func(t *testing.T) {
		empty := &domain.RegistryFilter{}
		noOperator := &domain.RegistryFilter{DomainID: &query.UUIDFilter{}}
		for name, r := range map[string]domain.RegistryRelationFilter{
			"some":            {Some: empty},
			"every":           {Every: empty},
			"none":            {None: empty},
			"an empty UUID":   {Some: noOperator},
			"no mode":         {},
			"with a good one": {Exists: new(true), None: empty},
		} {
			_, err := e.store.GlobalSearch(e.admin, domain.SearchInput{Filter: relation(r)})
			if err == nil {
				t.Errorf("%s: no error", name)
				continue
			}
			wantCode(t, err, "domain_search_bad-request")
		}
	})
	t.Run("a relation filter nested in a nested filter", func(t *testing.T) {
		got := byName(domain.Filter{And: []domain.Filter{
			relation(domain.RegistryRelationFilter{Some: only(f.a)}),
			{Not: []domain.Filter{relation(domain.RegistryRelationFilter{Some: only(f.b)})}},
		}})
		if !slices.Equal(got, []string{"d2"}) {
			t.Errorf("domains = %v, want [d2]", got)
		}
	})
}
