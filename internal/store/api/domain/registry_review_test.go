package domainstore_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestGlobalSearchRegistriesTakesAMonitor(t *testing.T) {
	e := newEnv(t)
	seedRelations(t, e)
	res, err := e.store.Registries().GlobalSearch(userCtx(rbac.Monitor), domain.RegistrySearchInput{})
	if err != nil || res.Total != 5 {
		t.Fatalf("monitor search = %+v, %v, want the 5 relations like the domain search", res, err)
	}
}

// A monitor lists the registries of the domains a search returned, as the field
// Domain.containerRegistries under adminDomains does, and gets every row.
func TestMonitorListsTheRegistriesOfTheDomains(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	res, err := e.store.Registries().List(userCtx(rbac.Monitor), domain.RegistryListInput{
		Domains: []entity.DomainID{f.d1.ID, f.d2.ID, f.d3.ID},
	})
	if err != nil || len(res.Failed) != 0 || len(res.Successes) != 3 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	want := map[entity.DomainID]int{f.d1.ID: 3, f.d2.ID: 2, f.d3.ID: 0}
	for _, l := range res.Successes {
		if p := l.Page; len(p.Items) != want[l.DomainID] || p.Total != want[l.DomainID] {
			t.Errorf("page of %v = %+v, want %d rows", l.DomainID, p, want[l.DomainID])
		}
	}
}

// A caller that reads a domain and none of its registries has an empty page and a total of 0.
func TestListRegistriesWithNoReadableRegistry(t *testing.T) {
	e, reader := partialEnv(t)
	f := seedRelations(t, e)
	reader[f.d1.ID.Runtime()] = rbac.PermissionRead
	res, err := e.store.Registries().List(e.user, domain.RegistryListInput{Domains: []entity.DomainID{f.d1.ID}})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 0 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if p := res.Successes[0].Page; len(p.Items) != 0 || p.Total != 0 || p.HasNext || p.HasPrevious {
		t.Errorf("page = %+v, want empty with total 0", p)
	}
}

// An offset past the end has no row, keeps the total and has a previous page.
func TestListRegistriesWithAnOffsetPastTheTotal(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	want := map[entity.DomainID]int{f.d1.ID: 3, f.d2.ID: 2, f.d3.ID: 0}
	for _, skip := range []query.Skip{{}, {Items: true}} {
		res, err := e.store.Registries().List(e.admin, domain.RegistryListInput{
			Domains: []entity.DomainID{f.d1.ID, f.d2.ID, f.d3.ID}, Page: query.Page{Limit: new(2), Offset: new(10)}, Skip: skip,
		})
		if err != nil || len(res.Successes) != 3 {
			t.Fatalf("skip %+v: result = %+v, %v", skip, res, err)
		}
		for _, l := range res.Successes {
			p, n := l.Page, want[l.DomainID]
			if len(p.Items) != 0 || p.Total != n || p.HasNext || p.HasPrevious != (n > 0) {
				t.Errorf("skip %+v: page of %v = %+v, want no item, total %d, previous %v", skip, l.DomainID, p, n, n > 0)
			}
		}
	}
}

// The filter on the registry id narrows the registries the gate checks, and the page still
// holds only the readable ones.
func TestListRegistriesNarrowsTheCandidatesByTheFilter(t *testing.T) {
	e := newEnv(t)
	f := seedRelations(t, e)
	cases := map[string]struct {
		filter *query.UUIDFilter
		want   []entity.ContainerRegistryNamespaceID
	}{
		"equals":     {uuidIs(f.b), []entity.ContainerRegistryNamespaceID{f.b}},
		"in":         {&query.UUIDFilter{In: []uuid.UUID{f.a.UUID(), f.c.UUID()}}, sortedRegistries(f.a, f.c)},
		"not equals": {&query.UUIDFilter{NotEquals: new(f.a.UUID())}, sortedRegistries(f.b, f.c)},
		"not in":     {&query.UUIDFilter{NotIn: []uuid.UUID{f.a.UUID(), f.b.UUID()}}, []entity.ContainerRegistryNamespaceID{f.c}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			reader := fixedReader{f.d1.ID.Runtime(): rbac.PermissionRead, f.a.Runtime(): rbac.PermissionRead, f.b.Runtime(): rbac.PermissionRead, f.c.Runtime(): rbac.PermissionRead}
			store, tr := tracedStore(t, e, reader)
			res, err := store.Registries().List(e.user, domain.RegistryListInput{Domains: []entity.DomainID{f.d1.ID}, Filter: domain.RegistryFilter{RegistryID: c.filter}})
			if err != nil || len(res.Successes) != 1 {
				t.Fatalf("result = %+v, %v", res, err)
			}
			if got := registriesOf(res.Successes[0].Page.Items); !slices.Equal(got, c.want) {
				t.Errorf("registries = %v, want %v", got, c.want)
			}
			if reads := tr.reads(); len(reads) != 2 || !strings.Contains(reads[0], "cardinality") {
				t.Errorf("statements = %q, want the candidate read with the narrowing, then the page", reads)
			}
		})
	}
}
