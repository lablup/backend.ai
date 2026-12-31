package resolver_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
)

// listOps keeps the input of every list and search of the relations, and can turn the list of
// a domain into a failure.
type listOps struct {
	domainapi.RegistryOps
	mu       sync.Mutex
	lists    []domain.RegistryListInput
	searches []domain.RegistrySearchInput
	forbid   map[entity.DomainID]bool
}

func (l *listOps) List(ctx context.Context, in domain.RegistryListInput) (query.Partial[entity.DomainID, domain.RegistryList], error) {
	l.recordList(in)
	res, err := l.RegistryOps.List(ctx, in)
	if err != nil {
		return res, err
	}
	var kept []domain.RegistryList
	for _, list := range res.Successes {
		if l.forbid[list.DomainID] {
			res.Failed = append(res.Failed, query.Failure[entity.DomainID]{ID: list.DomainID, Err: errcode.NewEntity(domain.Type(), errcode.Search, errcode.Forbidden)})
			continue
		}
		kept = append(kept, list)
	}
	res.Successes = kept
	return res, nil
}

func (l *listOps) GlobalSearch(ctx context.Context, in domain.RegistrySearchInput) (query.Result[domain.RegistryRelation], error) {
	l.recordSearch(in)
	return l.RegistryOps.GlobalSearch(ctx, in)
}

func (l *listOps) recordList(in domain.RegistryListInput) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lists = append(l.lists, in)
}

func (l *listOps) recordSearch(in domain.RegistrySearchInput) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.searches = append(l.searches, in)
}

func (l *listOps) reads() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lists)
}

// listFixture relates three domains and three registries:
//
//	d1: a b c    d2: a    d3: (none)
type listFixture struct {
	a          *api
	ops        *listOps
	d1, d2, d3 domain.Domain
	regs       map[string]entity.ContainerRegistryNamespaceID
}

func newListFixture(t *testing.T) *listFixture {
	t.Helper()
	env := domainstoretest.New(t, migrationtest.New(t))
	ops := &listOps{RegistryOps: env.Store.Registries(), forbid: map[entity.DomainID]bool{}}
	res, err := resolver.New(domainapi.Stores{Domains: env.Store, Registries: ops}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	res.Options.NodeWait = 100 * time.Millisecond
	f := &listFixture{
		a:    &api{env: env, h: resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)},
		ops:  ops,
		regs: map[string]entity.ContainerRegistryNamespaceID{},
	}
	f.d1, f.d2, f.d3 = env.Create(t, "d1"), env.Create(t, "d2"), env.Create(t, "d3")
	for _, n := range []string{"a", "b", "c"} {
		f.regs[n] = env.Registry(t, n)
	}
	for d, names := range map[domain.Domain][]string{f.d1: {"a", "b", "c"}, f.d2: {"a"}} {
		for _, n := range names {
			wantOK(t, f.a.admin(t, linkMutation, map[string]any{"input": map[string]any{"domainId": idOf(d), "containerRegistryId": f.regs[n].UUID().String()}}))
		}
	}
	return f
}

func (f *listFixture) reg(n string) string { return f.regs[n].UUID().String() }

// registries returns the registry ids of the relations of a page, sorted.
func (f *listFixture) names(ids []string) []string {
	byID := map[string]string{}
	for n, id := range f.regs {
		byID[id.UUID().String()] = n
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = byID[id]
	}
	slices.Sort(out)
	return out
}

type registryPage struct {
	TotalCount int `json:"totalCount"`
	Items      []struct {
		DomainID            string `json:"domainId"`
		ContainerRegistryID string `json:"containerRegistryId"`
	} `json:"items"`
}

func (p registryPage) registries() []string {
	out := make([]string, len(p.Items))
	for i, it := range p.Items {
		out[i] = it.ContainerRegistryID
	}
	return out
}

// domainPages decodes the `adminDomains` items of a query that selects `name` and the pages
// under the response key key, by domain name.
func domainPages(t *testing.T, r response, key string) map[string]registryPage {
	t.Helper()
	var page struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(r.Data["adminDomains"], &page); err != nil {
		t.Fatal(err)
	}
	out := map[string]registryPage{}
	for _, it := range page.Items {
		var name string
		if err := json.Unmarshal(it["name"], &name); err != nil {
			t.Fatal(err)
		}
		var p registryPage
		if err := json.Unmarshal(it[key], &p); err != nil {
			t.Fatalf("%s of %s: %v", key, name, err)
		}
		out[name] = p
	}
	return out
}

const listSelection = `totalCount items { domainId containerRegistryId }`

func TestDomainContainerRegistries(t *testing.T) {
	f := newListFixture(t)
	pages := func(args string) map[string]registryPage {
		t.Helper()
		r := f.a.admin(t, `{ adminDomains { items { name containerRegistries`+args+` { `+listSelection+` } } } }`, nil)
		wantOK(t, r)
		return domainPages(t, r, "containerRegistries")
	}
	t.Run("the relations under each domain", func(t *testing.T) {
		got := pages("")
		if p := got["d1"]; p.TotalCount != 3 || !slices.Equal(f.names(p.registries()), []string{"a", "b", "c"}) {
			t.Errorf("d1 = %+v", p)
		}
		if p := got["d2"]; p.TotalCount != 1 || !slices.Equal(f.names(p.registries()), []string{"a"}) || p.Items[0].DomainID != idOf(f.d2) {
			t.Errorf("d2 = %+v", p)
		}
		if p := got["d3"]; p.TotalCount != 0 || len(p.Items) != 0 {
			t.Errorf("d3 = %+v, want an empty page", p)
		}
	})
	t.Run("filter", func(t *testing.T) {
		got := pages(`(filter: {containerRegistryId: {in: ["` + f.reg("b") + `", "` + f.reg("c") + `"]}})`)
		if p := got["d1"]; p.TotalCount != 2 || !slices.Equal(f.names(p.registries()), []string{"b", "c"}) {
			t.Errorf("d1 = %+v", p)
		}
		if p := got["d2"]; p.TotalCount != 0 || len(p.Items) != 0 {
			t.Errorf("d2 = %+v, want an empty page", p)
		}
	})
	t.Run("paging of each parent", func(t *testing.T) {
		got := pages(`(limit: 2)`)
		if p := got["d1"]; p.TotalCount != 3 || len(p.Items) != 2 {
			t.Errorf("d1 = %+v, want 2 items of 3", p)
		}
		if p := got["d2"]; p.TotalCount != 1 || len(p.Items) != 1 {
			t.Errorf("d2 = %+v, want 1 item of 1", p)
		}
		got = pages(`(limit: 2, offset: 2)`)
		if p := got["d1"]; p.TotalCount != 3 || len(p.Items) != 1 {
			t.Errorf("d1 = %+v, want the last item of 3", p)
		}
		if p := got["d2"]; p.TotalCount != 1 || len(p.Items) != 0 {
			t.Errorf("d2 = %+v, want no item of 1", p)
		}
	})
	t.Run("a negative limit is a bad request", func(t *testing.T) {
		r := f.a.admin(t, `{ node(id: "`+relayID(f.d1)+`") { ... on Domain { containerRegistries(limit: -1) { totalCount } } } }`, nil)
		wantCode(t, r, "pagination_search_bad-request")
	})
}

func TestDomainContainerRegistriesAreOneReadForAllTheParents(t *testing.T) {
	f := newListFixture(t)
	f.ops.lists = nil
	r := f.a.admin(t, `{ adminDomains { items { name containerRegistries { totalCount } } } }`, nil)
	wantOK(t, r)
	if got := f.ops.reads(); got != 1 {
		t.Fatalf("relation reads = %d, want 1", got)
	}
	if got := len(f.ops.lists[0].Domains); got != 3 {
		t.Errorf("domains of the read = %d, want the 3 parents", got)
	}

	t.Run("fields with other arguments are read on their own", func(t *testing.T) {
		f.ops.lists = nil
		r := f.a.admin(t, `{ adminDomains { items { name one: containerRegistries(limit: 1) { totalCount items { containerRegistryId } } two: containerRegistries(limit: 2) { items { containerRegistryId } } same: containerRegistries(limit: 1) { totalCount items { containerRegistryId } } } } }`, nil)
		wantOK(t, r)
		if got := f.ops.reads(); got != 2 {
			t.Fatalf("relation reads = %d, want 2, one for each set of arguments", got)
		}
		for _, in := range f.ops.lists {
			if len(in.Domains) != 3 {
				t.Errorf("a read has %d domains, want the 3 parents", len(in.Domains))
			}
		}
		one, two := domainPages(t, r, "one"), domainPages(t, r, "two")
		if len(one["d1"].Items) != 1 || len(two["d1"].Items) != 2 || one["d1"].TotalCount != 3 {
			t.Errorf("one = %+v, two = %+v", one["d1"], two["d1"])
		}
	})
	t.Run("another request reads again", func(t *testing.T) {
		f.ops.lists = nil
		wantOK(t, f.a.admin(t, `{ adminDomains { items { containerRegistries { totalCount } } } }`, nil))
		if got := f.ops.reads(); got != 1 {
			t.Errorf("relation reads = %d, want 1", got)
		}
	})
}

func TestDomainContainerRegistriesReadOnlyTheSelectedParts(t *testing.T) {
	f := newListFixture(t)
	cases := []struct {
		name, selection string
		skip            query.Skip
	}{
		{"count only", `totalCount`, query.Skip{Items: true}},
		{"items only", `items { containerRegistryId }`, query.Skip{Total: true}},
		{"both", `totalCount items { containerRegistryId }`, query.Skip{}},
		{"neither", `__typename`, query.Skip{Total: true, Items: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f.ops.lists = nil
			wantOK(t, f.a.admin(t, `{ adminDomains { items { containerRegistries { `+c.selection+` } } } }`, nil))
			switch {
			case c.skip == (query.Skip{Total: true, Items: true}) && f.ops.reads() == 0:
				// a read that skips both parts is the store's no-op; the resolver still asks
				return
			case f.ops.reads() != 1 || f.ops.lists[0].Skip != c.skip:
				t.Fatalf("lists = %+v, want one read with skip %+v", f.ops.lists, c.skip)
			}
		})
	}
	t.Run("the count of the selection is right and the rows are left out", func(t *testing.T) {
		r := f.a.admin(t, `{ adminDomains { items { name containerRegistries { totalCount } } } }`, nil)
		wantOK(t, r)
		if p := domainPages(t, r, "containerRegistries"); p["d1"].TotalCount != 3 || len(p["d1"].Items) != 0 {
			t.Errorf("d1 = %+v", p["d1"])
		}
	})
}

// A parent the caller may not read is an error of its own field, and the other parents are answered.
func TestDomainContainerRegistriesFailPerParent(t *testing.T) {
	f := newListFixture(t)
	f.ops.forbid[f.d2.ID] = true
	r := f.a.admin(t, `{ one: node(id: "`+relayID(f.d1)+`") { ... on Domain { containerRegistries { totalCount } } }
		two: node(id: "`+relayID(f.d2)+`") { ... on Domain { containerRegistries { totalCount } } } }`, nil)
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != "domain_search_forbidden" {
		t.Fatalf("errors = %+v, want one forbidden error", r.Errors)
	}
	if string(r.Data["two"]) != "null" {
		t.Errorf("two = %s, want null", r.Data["two"])
	}
	if got := string(r.Data["one"]); !strings.Contains(got, `"totalCount":3`) {
		t.Errorf("one = %s, want the relations of d1", got)
	}
}

func TestGlobalDomainContainerRegistries(t *testing.T) {
	f := newListFixture(t)
	search := func(args string) registryPage {
		t.Helper()
		r := f.a.admin(t, `{ adminDomainContainerRegistries`+args+` { `+listSelection+` } }`, nil)
		wantOK(t, r)
		var p registryPage
		if err := json.Unmarshal(r.Data["adminDomainContainerRegistries"], &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Run("every relation", func(t *testing.T) {
		if p := search(""); p.TotalCount != 4 || len(p.Items) != 4 {
			t.Errorf("page = %+v, want 4 relations", p)
		}
	})
	t.Run("filter by the domain and the registry", func(t *testing.T) {
		p := search(`(filter: {domainId: {equals: "` + idOf(f.d1) + `"}, containerRegistryId: {notEquals: "` + f.reg("a") + `"}})`)
		if p.TotalCount != 2 || !slices.Equal(f.names(p.registries()), []string{"b", "c"}) {
			t.Errorf("page = %+v, want the registries b and c of d1", p)
		}
		p = search(`(filter: {OR: [{domainId: {equals: "` + idOf(f.d2) + `"}}, {containerRegistryId: {equals: "` + f.reg("c") + `"}}]})`)
		if p.TotalCount != 2 {
			t.Errorf("or = %+v, want 2 relations", p)
		}
		p = search(`(filter: {NOT: [{domainId: {equals: "` + idOf(f.d1) + `"}}]})`)
		if p.TotalCount != 1 || p.Items[0].DomainID != idOf(f.d2) {
			t.Errorf("not = %+v, want the relation of d2", p)
		}
	})
	t.Run("paging", func(t *testing.T) {
		if p := search(`(limit: 2, offset: 3)`); p.TotalCount != 4 || len(p.Items) != 1 {
			t.Errorf("page = %+v, want the last relation of 4", p)
		}
	})
	t.Run("an empty list of a nested filter is a bad request", func(t *testing.T) {
		wantCode(t, f.a.admin(t, `{ adminDomainContainerRegistries(filter: {AND: []}) { totalCount } }`, nil), "request_validate_bad-request")
	})
	t.Run("only a superadmin", func(t *testing.T) {
		r := f.a.post(t, f.a.env.User, `{ adminDomainContainerRegistries { totalCount } }`, nil)
		wantCode(t, r, "domain_search_forbidden")
	})
	t.Run("the selection", func(t *testing.T) {
		cases := []struct {
			selection string
			skip      query.Skip
		}{
			{`totalCount`, query.Skip{Items: true}},
			{`items { domainId }`, query.Skip{Total: true}},
			{`totalCount items { domainId }`, query.Skip{}},
		}
		for _, c := range cases {
			f.ops.searches = nil
			wantOK(t, f.a.admin(t, `{ adminDomainContainerRegistries(limit: 2) { `+c.selection+` } }`, nil))
			if len(f.ops.searches) != 1 || f.ops.searches[0].Skip != c.skip {
				t.Errorf("%s: searches = %+v, want one with skip %+v", c.selection, f.ops.searches, c.skip)
			}
		}
	})
}

func TestGlobalDomainsFilterByTheRelations(t *testing.T) {
	f := newListFixture(t)
	names := func(filter string) []string {
		t.Helper()
		r := f.a.admin(t, `{ adminDomains(filter: `+filter+`, orderBy: [{name: ASC}]) { items { name } } }`, nil)
		wantOK(t, r)
		return pageNames(t, r)
	}
	b := `{containerRegistryId: {equals: "` + f.reg("b") + `"}}`
	a := `{containerRegistryId: {equals: "` + f.reg("a") + `"}}`
	cases := []struct {
		name, filter string
		want         []string
	}{
		{"some", `{containerRegistries: {some: ` + b + `}}`, []string{"d1"}},
		{"some of a registry two domains have", `{containerRegistries: {some: ` + a + `}}`, []string{"d1", "d2"}},
		{"none", `{containerRegistries: {none: ` + b + `}}`, []string{"d2", "d3"}},
		{"every holds for a domain with no relation", `{containerRegistries: {every: ` + a + `}}`, []string{"d2", "d3"}},
		{"exists", `{containerRegistries: {exists: true}}`, []string{"d1", "d2"}},
		{"does not exist", `{containerRegistries: {exists: false}}`, []string{"d3"}},
		{"with the fields of the domain", `{name: {equals: "d1"}, containerRegistries: {some: ` + a + `}}`, []string{"d1"}},
		{"inside OR", `{OR: [{containerRegistries: {some: ` + b + `}}, {containerRegistries: {exists: false}}]}`, []string{"d1", "d3"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := names(c.filter); !slices.Equal(got, c.want) {
				t.Errorf("domains = %v, want %v", got, c.want)
			}
		})
	}
	for _, mode := range []string{"some", "every", "none"} {
		t.Run("an empty "+mode+" is a bad request", func(t *testing.T) {
			wantCode(t, f.a.admin(t, `{ adminDomains(filter: {containerRegistries: {`+mode+`: {}}}) { totalCount } }`, nil), "domain_search_bad-request")
		})
	}
	t.Run("a relation filter that sets no operator is a bad request", func(t *testing.T) {
		wantCode(t, f.a.admin(t, `{ adminDomains(filter: {containerRegistries: {}}) { totalCount } }`, nil), "domain_search_bad-request")
	})
}
