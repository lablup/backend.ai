package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	artifactstoragestore "github.com/lablup/backend.ai/internal/store/api/artifactstorage"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	retentionpolicystore "github.com/lablup/backend.ai/internal/store/api/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const domainFields = `id entityId name description isDefault desiredState state createdAt updatedAt`

type api struct {
	env *domainstoretest.Env
	h   http.Handler
}

func newAPI(t *testing.T) *api {
	t.Helper()
	env := domainstoretest.New(t, dbtest.New(t))
	res, err := resolver.New(domainapi.Stores{Domains: env.Store, Registries: env.Store.Registries()}, &historyapitest.Fake{})
	if err != nil {
		t.Fatal(err)
	}
	useStores(t, env.Pool, res)
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)
	return &api{env: env, h: h}
}

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// useStores gives the resolver the retention policy and the artifact storage stores on pool. The
// session Ops stays unwired: a session field answers not-implemented.
func useStores(t *testing.T, pool *pgxpool.Pool, res *resolver.Resolver) {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	retention, err := retentionpolicystore.New(retentionpolicystore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Graph: graph.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	storages, err := artifactstoragestore.New(artifactstoragestore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Graph: graph.New(), Positions: writepos.New(), Registry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	res.UseRetentionPolicies(retention)
	res.UseArtifactStorages(storages)
}

// post runs the query as the caller of ctx.
func (a *api) post(t *testing.T, ctx context.Context, query string, variables map[string]any) response {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	var out response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return out
}

func (a *api) admin(t *testing.T, query string, variables map[string]any) response {
	t.Helper()
	return a.post(t, a.env.Admin, query, variables)
}

func wantOK(t *testing.T, r response) {
	t.Helper()
	if len(r.Errors) > 0 {
		t.Fatalf("errors = %+v", r.Errors)
	}
}

func wantCode(t *testing.T, r response, code string) {
	t.Helper()
	if len(r.Errors) != 1 || r.Errors[0].Extensions["code"] != code {
		t.Fatalf("errors = %+v, want code %s", r.Errors, code)
	}
}

func node(t *testing.T, r response, field string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.Data[field], &out); err != nil {
		t.Fatalf("%s: %v", field, err)
	}
	return out
}

// typeWithNoLoader is the type name of an id that is no node of the schema: node and nodes answer
// null for it.
const typeWithNoLoader = "NoSuchNode"

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func idOf(d domain.Domain) string { return d.ID.UUID().String() }

func relayID(d domain.Domain) string { return compat.EncodeRelayID("Domain", d.ID.UUID()) }

func pageNames(t *testing.T, r response) []string {
	t.Helper()
	var page struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
		TotalCount int `json:"totalCount"`
	}
	if err := json.Unmarshal(r.Data["adminDomains"], &page); err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(page.Items))
	for i, it := range page.Items {
		out[i] = it.Name
	}
	return out
}

func TestCreate(t *testing.T) {
	a := newAPI(t)
	const q = `mutation($input: CreateDomainInput!) { adminCreateDomain(input: $input) { ` + domainFields + ` } }`
	r := a.admin(t, q, map[string]any{"input": map[string]any{"name": "alpha", "description": "first"}})
	wantOK(t, r)
	n := node(t, r, "adminCreateDomain")
	entityID, err := uuid.Parse(n["entityId"].(string))
	if err != nil {
		t.Fatalf("entityId = %v", n["entityId"])
	}
	if n["id"] != compat.EncodeRelayID("Domain", entityID) {
		t.Errorf("id = %v, want the Relay id of the entity id", n["id"])
	}
	if n["name"] != "alpha" || n["description"] != "first" || n["isDefault"] != false || n["state"] != "READY" ||
		n["desiredState"] != nil || n["createdAt"] == nil || n["updatedAt"] == nil {
		t.Errorf("domain = %v", n)
	}

	r = a.admin(t, q, map[string]any{"input": map[string]any{"name": "beta"}})
	wantOK(t, r)
	if node(t, r, "adminCreateDomain")["description"] != nil {
		t.Errorf("description of a domain without one = %v", node(t, r, "adminCreateDomain")["description"])
	}
}

func TestCreateErrors(t *testing.T) {
	a := newAPI(t)
	const q = `mutation($input: CreateDomainInput!) { adminCreateDomain(input: $input) { id } }`
	create := func(name string) map[string]any { return map[string]any{"input": map[string]any{"name": name}} }
	a.env.Create(t, "dup")

	wantCode(t, a.admin(t, q, create("")), "request_validate_bad-request")
	wantCode(t, a.admin(t, q, create(strings.Repeat("a", entity.MaxDomainNameLength+1))), "request_validate_bad-request")
	wantCode(t, a.admin(t, q, map[string]any{"input": map[string]any{"name": "d", "description": strings.Repeat("a", domain.MaxDescriptionLength+1)}}), "request_validate_bad-request")
	wantCode(t, a.admin(t, q, map[string]any{"input": map[string]any{}}), "request_parse_bad-request")
	wantCode(t, a.admin(t, q, create("a\x00b")), "domain_create_bad-request")
	wantCode(t, a.admin(t, q, create("dup")), "domain_create_conflict")
	wantCode(t, a.post(t, a.env.User, q, create("mine")), "domain_create_forbidden")
}

func TestGet(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `query($id: UUID!) { domain(id: $id) { ` + domainFields + ` } }`
	r := a.admin(t, q, map[string]any{"id": idOf(d)})
	wantOK(t, r)
	if n := node(t, r, "domain"); n["entityId"] != idOf(d) || n["name"] != "alpha" || n["state"] != "READY" {
		t.Errorf("domain = %v", n)
	}

	if _, err := a.env.Store.SoftDelete(a.env.Admin, d.ID); err != nil {
		t.Fatal(err)
	}
	r = a.admin(t, q, map[string]any{"id": idOf(d)})
	wantOK(t, r)
	if node(t, r, "domain")["state"] != "DELETED" {
		t.Errorf("a soft deleted domain = %v", node(t, r, "domain"))
	}
}

func TestGetErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `query($id: UUID!) { domain(id: $id) { id } }`
	wantCode(t, a.admin(t, q, map[string]any{"id": newID()}), "domain_read_not-found")
	wantCode(t, a.post(t, a.env.User, q, map[string]any{"id": idOf(d)}), "domain_read_forbidden")
}

func TestNodeAndNodes(t *testing.T) {
	a := newAPI(t)
	one, two := a.env.Create(t, "one"), a.env.Create(t, "two")
	gone := compat.EncodeRelayID("Domain", uuid.Must(uuid.NewV7()))
	other := compat.EncodeRelayID(typeWithNoLoader, uuid.Must(uuid.NewV7()))

	r := a.admin(t, `query($id: ID!) { node(id: $id) { id ... on Domain { name } } }`, map[string]any{"id": relayID(one)})
	wantOK(t, r)
	if n := node(t, r, "node"); n["id"] != relayID(one) || n["name"] != "one" {
		t.Errorf("node = %v", n)
	}

	r = a.admin(t, `query($ids: [ID!]!) { nodes(ids: $ids) { id ... on Domain { name } } }`,
		map[string]any{"ids": []string{relayID(two), gone, other, relayID(one), relayID(two)}})
	wantOK(t, r)
	var nodes []map[string]any
	if err := json.Unmarshal(r.Data["nodes"], &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 5 || nodes[0]["name"] != "two" || nodes[1] != nil || nodes[2] != nil || nodes[3]["name"] != "one" || nodes[4]["name"] != "two" {
		t.Errorf("nodes = %v, want the input order with null for a missing id and another type", nodes)
	}

	r = a.post(t, a.env.User, `query($id: ID!) { node(id: $id) { id } }`, map[string]any{"id": relayID(one)})
	wantOK(t, r)
	if string(r.Data["node"]) != "null" {
		t.Errorf("an unreadable domain = %s, want null", r.Data["node"])
	}
	wantCode(t, a.admin(t, `query { node(id: "!") { id } }`, nil), "relay_read_bad-request")
}

func TestUpdate(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `mutation($id: UUID!, $input: UpdateDomainInput!) { updateDomain(id: $id, input: $input) { name description } }`
	update := func(input map[string]any) response {
		return a.admin(t, q, map[string]any{"id": idOf(d), "input": input})
	}

	r := update(map[string]any{"name": "renamed", "description": "text"})
	wantOK(t, r)
	if n := node(t, r, "updateDomain"); n["name"] != "renamed" || n["description"] != "text" {
		t.Errorf("domain = %v", n)
	}
	r = update(map[string]any{"description": "changed"})
	wantOK(t, r)
	if n := node(t, r, "updateDomain"); n["name"] != "renamed" || n["description"] != "changed" {
		t.Errorf("a field left out stays: %v", n)
	}
	r = update(map[string]any{})
	wantOK(t, r)
	if n := node(t, r, "updateDomain"); n["name"] != "renamed" || n["description"] != "changed" {
		t.Errorf("an empty input changes nothing: %v", n)
	}
}

func TestUpdateNullClearsTheDescription(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `mutation($id: UUID!, $input: UpdateDomainInput!) { updateDomain(id: $id, input: $input) { name description } }`
	update := func(input map[string]any) map[string]any {
		r := a.admin(t, q, map[string]any{"id": idOf(d), "input": input})
		wantOK(t, r)
		return node(t, r, "updateDomain")
	}
	update(map[string]any{"description": "text"})
	if n := update(map[string]any{"name": "renamed"}); n["description"] != "text" {
		t.Errorf("a description left out stays: %v", n)
	}
	if n := update(map[string]any{"description": nil}); n["description"] != nil || n["name"] != "renamed" {
		t.Errorf("a description sent as null is cleared: %v", n)
	}

	update(map[string]any{"description": "again"})
	b, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput", map[string]any{"items": []any{
		map[string]any{"id": idOf(d), "input": map[string]any{"description": nil}}}})
	wantOK(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["description"] != nil {
		t.Errorf("a bulk item with null = %+v", b)
	}
}

func TestUpdateDescriptionOverTheLimit(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	const q = `mutation($id: UUID!, $input: UpdateDomainInput!) { updateDomain(id: $id, input: $input) { id } }`
	long := strings.Repeat("a", domain.MaxDescriptionLength+1)
	r := a.admin(t, q, map[string]any{"id": idOf(d), "input": map[string]any{"description": long}})
	if len(r.Errors) != 1 {
		t.Fatalf("errors = %+v, want one", r.Errors)
	}
}

func TestResolverNeedsEveryOps(t *testing.T) {
	a := newAPI(t)
	stores := domainapi.Stores{Domains: a.env.Store, Registries: a.env.Store.Registries()}
	if _, err := resolver.New(domainapi.Stores{Registries: stores.Registries}, &historyapitest.Fake{}); err == nil {
		t.Error("New without the domain Ops returned no error")
	}
	if _, err := resolver.New(domainapi.Stores{Domains: stores.Domains}, &historyapitest.Fake{}); err == nil {
		t.Error("New without the domain registry Ops returned no error")
	}
	if _, err := resolver.New(stores, nil); err == nil {
		t.Error("New without the history Ops returned no error")
	}
}

func TestPartialBulkLinkAndUnlinkRegistry(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg")
	missing := newID()
	pair := map[string]any{"domainId": idOf(d), "containerRegistryId": reg.UUID().String()}
	absent := map[string]any{"domainId": missing, "containerRegistryId": reg.UUID().String()}
	const link = `mutation($input: PartialBulkLinkDomainContainerRegistryInput!) { partialBulkLinkDomainContainerRegistry(input: $input) {
		successes { id domainId containerRegistryId } failed { domainId containerRegistryId message } } }`
	const unlink = `mutation($input: PartialBulkUnlinkDomainContainerRegistryInput!) { partialBulkUnlinkDomainContainerRegistry(input: $input) {
		successes { purgedId domainId containerRegistryId } failed { domainId containerRegistryId message } } }`
	type payload struct {
		Successes []map[string]string `json:"successes"`
		Failed    []map[string]string `json:"failed"`
	}
	run := func(q, field string, items ...map[string]any) payload {
		r := a.admin(t, q, map[string]any{"input": map[string]any{"items": items}})
		wantOK(t, r)
		var out payload
		if err := json.Unmarshal(r.Data[field], &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := run(link, "partialBulkLinkDomainContainerRegistry", pair, absent)
	if len(got.Successes) != 1 || len(got.Failed) != 1 {
		t.Fatalf("link = %+v, want one success and one failed", got)
	}
	want := compat.EncodePairID("DomainContainerRegistry", d.ID.UUID(), reg.UUID())
	if got.Successes[0]["id"] != want || got.Successes[0]["domainId"] != idOf(d) || got.Failed[0]["domainId"] != missing || got.Failed[0]["message"] == "" {
		t.Errorf("link = %+v", got)
	}
	if again := run(link, "partialBulkLinkDomainContainerRegistry", pair); len(again.Successes) != 0 || len(again.Failed) != 1 {
		t.Errorf("link again = %+v, want the pair in failed", again)
	}

	got = run(unlink, "partialBulkUnlinkDomainContainerRegistry", pair, absent)
	if len(got.Successes) != 1 || len(got.Failed) != 1 || got.Successes[0]["purgedId"] != want {
		t.Errorf("unlink = %+v", got)
	}
	if again := run(unlink, "partialBulkUnlinkDomainContainerRegistry", pair); len(again.Successes) != 0 || len(again.Failed) != 1 {
		t.Errorf("unlink again = %+v, want the pair in failed", again)
	}
}

func TestPartialBulkLinkRegistryInputErrors(t *testing.T) {
	a := newAPI(t)
	pair := map[string]any{"domainId": newID(), "containerRegistryId": newID()}
	const q = `mutation($input: PartialBulkLinkDomainContainerRegistryInput!) { partialBulkLinkDomainContainerRegistry(input: $input) { failed { message } } }`
	if r := a.admin(t, q, map[string]any{"input": map[string]any{"items": []any{}}}); len(r.Errors) != 1 {
		t.Errorf("empty list: errors = %+v, want one", r.Errors)
	}
	if r := a.admin(t, q, map[string]any{"input": map[string]any{"items": []any{pair, pair}}}); len(r.Errors) != 1 {
		t.Errorf("repeated pair: errors = %+v, want one", r.Errors)
	}
}

func TestUpdateErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	a.env.Create(t, "taken")
	const q = `mutation($id: UUID!, $input: UpdateDomainInput!) { updateDomain(id: $id, input: $input) { id } }`
	update := func(ctx context.Context, id string, input map[string]any) response {
		return a.post(t, ctx, q, map[string]any{"id": id, "input": input})
	}

	wantCode(t, update(a.env.Admin, idOf(d), map[string]any{"name": ""}), "request_validate_bad-request")
	wantCode(t, update(a.env.Admin, idOf(d), map[string]any{"name": "a\x00b"}), "domain_update_bad-request")
	wantCode(t, update(a.env.Admin, idOf(d), map[string]any{"name": "taken"}), "domain_update_conflict")
	wantCode(t, update(a.env.Admin, newID(), map[string]any{"name": "x"}), "domain_update_not-found")
	wantCode(t, update(a.env.User, idOf(d), map[string]any{"name": "x"}), "domain_update_forbidden")

	purged := a.env.Create(t, "purged")
	a.setPurged(t, purged)
	wantCode(t, update(a.env.Admin, idOf(purged), map[string]any{"name": "x"}), "domain_update_conflict")
}

func (a *api) setPurged(t *testing.T, d domain.Domain) {
	t.Helper()
	if _, err := a.env.Store.SoftDelete(a.env.Admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.env.Store.Purge(a.env.Admin, d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestLifetime(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	run := func(op string) response {
		return a.admin(t, `mutation($id: UUID!) { `+op+`(id: $id) { state desiredState } }`, map[string]any{"id": idOf(d)})
	}

	wantCode(t, run("purgeDomain"), "domain_purge_conflict")

	r := run("deleteDomain")
	wantOK(t, r)
	if n := node(t, r, "deleteDomain"); n["state"] != "DELETED" || n["desiredState"] != nil {
		t.Errorf("after delete = %v", n)
	}
	wantOK(t, run("deleteDomain"))

	r = run("restoreDomain")
	wantOK(t, r)
	if node(t, r, "restoreDomain")["state"] != "READY" {
		t.Errorf("after restore = %v", node(t, r, "restoreDomain"))
	}

	wantOK(t, run("deleteDomain"))
	r = run("purgeDomain")
	wantOK(t, r)
	if node(t, r, "purgeDomain")["desiredState"] != "PURGED" {
		t.Errorf("after purge = %v", node(t, r, "purgeDomain"))
	}
	wantOK(t, run("purgeDomain"))
	wantCode(t, run("restoreDomain"), "domain_restore_conflict")
	wantCode(t, run("deleteDomain"), "domain_soft-delete_conflict")
}

func TestLifetimeErrors(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	for _, op := range []string{"deleteDomain", "restoreDomain", "purgeDomain"} {
		q := `mutation($id: UUID!) { ` + op + `(id: $id) { id } }`
		t.Run(op+" of a missing domain", func(t *testing.T) {
			r := a.admin(t, q, map[string]any{"id": newID()})
			if len(r.Errors) != 1 || !strings.HasSuffix(r.Errors[0].Extensions["code"].(string), "_not-found") {
				t.Fatalf("errors = %+v", r.Errors)
			}
		})
		t.Run(op+" by a user", func(t *testing.T) {
			r := a.post(t, a.env.User, q, map[string]any{"id": idOf(d)})
			if len(r.Errors) != 1 || !strings.HasSuffix(r.Errors[0].Extensions["code"].(string), "_forbidden") {
				t.Fatalf("errors = %+v", r.Errors)
			}
		})
	}
}

func TestSearchDefaultsToReady(t *testing.T) {
	a := newAPI(t)
	a.env.Create(t, "alpha")
	gone := a.env.Create(t, "gone")
	if _, err := a.env.Store.SoftDelete(a.env.Admin, gone.ID); err != nil {
		t.Fatal(err)
	}
	const q = `query($filter: AdminDomainFilter, $orderBy: [DomainOrderBy!], $limit: Int, $offset: Int) {
		adminDomains(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { items { name } totalCount } }`

	r := a.admin(t, q, nil)
	wantOK(t, r)
	if got := pageNames(t, r); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("names = %v, want only the ready domain", got)
	}
	r = a.admin(t, q, map[string]any{
		"filter":  map[string]any{"state": map[string]any{"in": []string{"READY", "DELETED"}}},
		"orderBy": []any{map[string]any{"name": "ASC"}},
	})
	if got := pageNames(t, r); !slices.Equal(got, []string{"alpha", "gone"}) {
		t.Errorf("names = %v", got)
	}
}

func TestSearchConvertsTheFilter(t *testing.T) {
	a := newAPI(t)
	alpha := a.env.Create(t, "alpha")
	a.env.Create(t, "Alps")
	a.env.Create(t, "beta")
	gone := a.env.Create(t, "betagone")
	purged := a.env.Create(t, "purged")
	if _, err := a.env.Store.SoftDelete(a.env.Admin, gone.ID); err != nil {
		t.Fatal(err)
	}
	a.setPurged(t, purged)

	cases := []struct {
		name   string
		filter string
		want   []string
	}{
		{"name startsWith", `{"name":{"startsWith":"al"}}`, []string{"alpha"}},
		{"name iStartsWith", `{"name":{"iStartsWith":"al"}}`, []string{"Alps", "alpha"}},
		{"name notEquals and contains", `{"name":{"notEquals":"beta","contains":"e"}}`, nil},
		{"entityId equals", `{"entityId":{"equals":"` + idOf(alpha) + `"}}`, []string{"alpha"}},
		{"entityId notIn", `{"entityId":{"notIn":["` + idOf(alpha) + `"]}}`, []string{"Alps", "beta"}},
		{"state deleted", `{"state":{"equals":"DELETED"}}`, []string{"betagone", "purged"}},
		{"state notIn", `{"state":{"notIn":["READY"]}}`, []string{"betagone", "purged"}},
		{"desiredState alone keeps the default state", `{"desiredState":{"in":["PURGED"]}}`, nil},
		{"desiredState in", `{"state":{"equals":"DELETED"},"desiredState":{"in":["PURGED"]}}`, []string{"purged"}},
		{"desiredState notEquals", `{"state":{"in":["READY","DELETED"]},"desiredState":{"notEquals":"PURGED"}}`, []string{"Alps", "alpha", "beta", "betagone"}},
		{"createdAt after the far future", `{"createdAt":{"after":"2999-01-01T00:00:00Z"}}`, nil},
		{"updatedAt before the far future", `{"updatedAt":{"before":"2999-01-01T00:00:00Z"}}`, []string{"Alps", "alpha", "beta"}},
		{"AND", `{"AND":[{"name":{"startsWith":"b"}},{"name":{"endsWith":"a"}}]}`, []string{"beta"}},
		{"OR", `{"OR":[{"name":{"equals":"alpha"}},{"name":{"equals":"beta"}}]}`, []string{"alpha", "beta"}},
		{"NOT", `{"NOT":[{"name":{"startsWith":"al"}}]}`, []string{"Alps", "beta"}},
		{"nested state reaches the default", `{"OR":[{"state":{"equals":"DELETED"}}]}`, []string{"betagone", "purged"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var filter map[string]any
			if err := json.Unmarshal([]byte(c.filter), &filter); err != nil {
				t.Fatal(err)
			}
			r := a.admin(t, `query($filter: AdminDomainFilter) { adminDomains(filter: $filter, orderBy: [{name: ASC}]) { items { name } totalCount } }`,
				map[string]any{"filter": filter})
			wantOK(t, r)
			got := pageNames(t, r)
			// Name order is the order of the database collation, so compare as a set.
			slices.Sort(got)
			want := slices.Clone(c.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("names = %v, want %v", got, want)
			}
		})
	}
}

func TestSearchOrderAndPage(t *testing.T) {
	a := newAPI(t)
	for _, n := range []string{"c", "a", "b", "d"} {
		a.env.Create(t, n)
	}
	const q = `query($orderBy: [DomainOrderBy!], $limit: Int, $offset: Int) {
		adminDomains(orderBy: $orderBy, limit: $limit, offset: $offset) { items { name } totalCount } }`
	names := func(vars map[string]any) []string {
		r := a.admin(t, q, vars)
		wantOK(t, r)
		return pageNames(t, r)
	}

	if got := names(map[string]any{"orderBy": []any{map[string]any{"name": "DESC"}}, "limit": 2, "offset": 1}); !slices.Equal(got, []string{"c", "b"}) {
		t.Errorf("names = %v, want [c b]", got)
	}
	var page struct {
		TotalCount int `json:"totalCount"`
	}
	r := a.admin(t, q, map[string]any{"limit": 1})
	if err := json.Unmarshal(r.Data["adminDomains"], &page); err != nil || page.TotalCount != 4 {
		t.Errorf("totalCount = %d, %v, want the count of all matches", page.TotalCount, err)
	}
	if got := names(map[string]any{"orderBy": []any{map[string]any{"createdAt": "ASC"}}, "limit": 1}); !slices.Equal(got, []string{"c"}) {
		t.Errorf("oldest = %v, want [c]", got)
	}
	if got := names(map[string]any{"orderBy": []any{map[string]any{"updatedAt": "DESC"}, map[string]any{"name": "ASC"}}, "limit": 1}); !slices.Equal(got, []string{"d"}) {
		t.Errorf("most recently updated = %v, want [d]", got)
	}
	if got := names(map[string]any{"limit": 0}); len(got) != 0 {
		t.Errorf("limit 0 = %v", got)
	}
	if got := names(nil); len(got) != 4 {
		t.Errorf("no arguments = %v", got)
	}
}

// The list operators of a string filter select by the list.
func TestSearchListOperators(t *testing.T) {
	a := newAPI(t)
	for _, name := range []string{"alpha", "Alps", "beta"} {
		a.env.Create(t, name)
	}
	const q = `query($filter: AdminDomainFilter) { adminDomains(filter: $filter, orderBy: [{name: ASC}]) { totalCount items { name } } }`
	cases := []struct {
		name   string
		filter map[string]any
		want   []string
	}{
		{"in", map[string]any{"name": map[string]any{"in": []string{"alpha", "zzz"}}}, []string{"alpha"}},
		{"notIn", map[string]any{"name": map[string]any{"notIn": []string{"alpha"}}}, []string{"Alps", "beta"}},
		{"iIn", map[string]any{"name": map[string]any{"iIn": []string{"ALPS"}}}, []string{"Alps"}},
		{"iNotIn", map[string]any{"name": map[string]any{"iNotIn": []string{"ALPHA"}}}, []string{"Alps", "beta"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := a.admin(t, q, map[string]any{"filter": c.filter})
			wantOK(t, r)
			got := pageNames(t, r)
			slices.Sort(got)
			slices.Sort(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("names = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSearchErrors(t *testing.T) {
	a := newAPI(t)
	a.env.Create(t, "alpha")
	const q = `query($filter: AdminDomainFilter, $orderBy: [DomainOrderBy!], $limit: Int, $offset: Int) {
		adminDomains(filter: $filter, orderBy: $orderBy, limit: $limit, offset: $offset) { totalCount } }`
	cases := []struct {
		name string
		vars map[string]any
		code string
	}{
		{"negative limit", map[string]any{"limit": -1}, "pagination_search_bad-request"},
		{"negative offset", map[string]any{"offset": -1}, "pagination_search_bad-request"},
		{"empty orderBy", map[string]any{"orderBy": []any{}}, "request_validate_bad-request"},
		{"order key with two fields", map[string]any{"orderBy": []any{map[string]any{"name": "ASC", "createdAt": "ASC"}}}, "request_validate_bad-request"},
		{"order key with none", map[string]any{"orderBy": []any{map[string]any{}}}, "request_validate_bad-request"},
		{"empty enum list", map[string]any{"filter": map[string]any{"state": map[string]any{"in": []string{}}}}, "request_validate_bad-request"},
		{"empty nested list", map[string]any{"filter": map[string]any{"AND": []any{}}}, "request_validate_bad-request"},
		{"unknown state", map[string]any{"filter": map[string]any{"state": map[string]any{"equals": "GONE"}}}, "request_parse_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantCode(t, a.admin(t, q, c.vars), c.code)
		})
	}
	t.Run("forbidden to a user", func(t *testing.T) {
		wantCode(t, a.post(t, a.env.User, q, nil), "domain_search_forbidden")
	})
}

type bulk struct {
	Successes []map[string]any `json:"successes"`
	Failed    []struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	} `json:"failed"`
}

func (a *api) bulk(t *testing.T, ctx context.Context, op, inputType string, input map[string]any) (bulk, response) {
	t.Helper()
	r := a.post(t, ctx, `mutation($input: `+inputType+`!) { `+op+`(input: $input) { successes { entityId state desiredState name description } failed { id message } } }`,
		map[string]any{"input": input})
	var b bulk
	if len(r.Errors) == 0 {
		if err := json.Unmarshal(r.Data[op], &b); err != nil {
			t.Fatal(err)
		}
		if b.Successes == nil || b.Failed == nil {
			t.Fatalf("successes and failed are both lists: %s", r.Data[op])
		}
	}
	return b, r
}

func ids(list ...string) map[string]any { return map[string]any{"ids": list} }

func TestPartialBulkUpdateMixed(t *testing.T) {
	a := newAPI(t)
	one, two := a.env.Create(t, "one"), a.env.Create(t, "two")
	taken := a.env.Create(t, "taken")
	missing := newID()

	b, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput", map[string]any{"items": []any{
		map[string]any{"id": idOf(one), "input": map[string]any{"name": "uno"}},
		map[string]any{"id": missing, "input": map[string]any{"name": "nobody"}},
		map[string]any{"id": idOf(two), "input": map[string]any{"name": "taken"}},
		map[string]any{"id": idOf(taken), "input": map[string]any{"description": "kept"}},
	}})
	wantOK(t, r)
	if len(b.Successes) != 2 || b.Successes[0]["name"] != "uno" || b.Successes[1]["description"] != "kept" {
		t.Errorf("successes = %v", b.Successes)
	}
	if len(b.Failed) != 2 || b.Failed[0].ID != missing || b.Failed[1].ID != idOf(two) || b.Failed[0].Message == "" || b.Failed[1].Message == "" {
		t.Errorf("failed = %+v", b.Failed)
	}
	got := a.admin(t, `query($id: UUID!) { domain(id: $id) { name } }`, map[string]any{"id": idOf(two)})
	if node(t, got, "domain")["name"] != "two" {
		t.Errorf("a failed item changed the domain: %s", got.Data["domain"])
	}
}

func TestPartialBulkLifetime(t *testing.T) {
	a := newAPI(t)
	one, two := a.env.Create(t, "one"), a.env.Create(t, "two")
	missing := newID()

	b, r := a.bulk(t, a.env.Admin, "partialBulkPurgeDomain", "PartialBulkPurgeDomainInput", ids(idOf(one), missing))
	wantOK(t, r)
	if len(b.Successes) != 0 || len(b.Failed) != 2 {
		t.Errorf("purge of a ready domain and a missing one: %+v", b)
	}

	b, r = a.bulk(t, a.env.Admin, "partialBulkDeleteDomain", "PartialBulkDeleteDomainInput", ids(idOf(one), missing, idOf(two)))
	wantOK(t, r)
	if len(b.Successes) != 2 || b.Successes[0]["state"] != "DELETED" || len(b.Failed) != 1 || b.Failed[0].ID != missing {
		t.Errorf("delete = %+v", b)
	}

	b, r = a.bulk(t, a.env.Admin, "partialBulkPurgeDomain", "PartialBulkPurgeDomainInput", ids(idOf(one)))
	wantOK(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["desiredState"] != "PURGED" || len(b.Failed) != 0 {
		t.Errorf("purge = %+v", b)
	}

	b, r = a.bulk(t, a.env.Admin, "partialBulkRestoreDomain", "PartialBulkRestoreDomainInput", ids(idOf(one), idOf(two)))
	wantOK(t, r)
	if len(b.Successes) != 1 || b.Successes[0]["entityId"] != idOf(two) || b.Successes[0]["state"] != "READY" ||
		len(b.Failed) != 1 || b.Failed[0].ID != idOf(one) {
		t.Errorf("restore of a purged domain and a deleted one = %+v", b)
	}
}

func TestPartialBulkInputErrors(t *testing.T) {
	a := newAPI(t)
	id := newID()
	many := make([]string, 101)
	for i := range many {
		many[i] = newID()
	}
	ops := []struct{ op, input, field string }{
		{"partialBulkUpdateDomain", "PartialBulkUpdateDomainInput", "items"},
		{"partialBulkDeleteDomain", "PartialBulkDeleteDomainInput", "ids"},
		{"partialBulkRestoreDomain", "PartialBulkRestoreDomainInput", "ids"},
		{"partialBulkPurgeDomain", "PartialBulkPurgeDomainInput", "ids"},
	}
	for _, o := range ops {
		t.Run(o.op+" with an empty list", func(t *testing.T) {
			_, r := a.bulk(t, a.env.Admin, o.op, o.input, map[string]any{o.field: []any{}})
			wantCode(t, r, "request_validate_bad-request")
		})
		t.Run(o.op+" with no list", func(t *testing.T) {
			_, r := a.bulk(t, a.env.Admin, o.op, o.input, map[string]any{})
			wantCode(t, r, "request_parse_bad-request")
		})
	}
	t.Run("repeated id", func(t *testing.T) {
		_, r := a.bulk(t, a.env.Admin, "partialBulkDeleteDomain", "PartialBulkDeleteDomainInput", ids(id, id))
		wantCode(t, r, "request_validate_bad-request")
	})
	t.Run("repeated item", func(t *testing.T) {
		item := map[string]any{"id": id, "input": map[string]any{}}
		_, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput", map[string]any{"items": []any{item, item}})
		wantCode(t, r, "request_validate_bad-request")
	})
	t.Run("over 100", func(t *testing.T) {
		_, r := a.bulk(t, a.env.Admin, "partialBulkRestoreDomain", "PartialBulkRestoreDomainInput", ids(many...))
		wantCode(t, r, "request_validate_bad-request")
	})
	for name, item := range map[string]map[string]any{
		"missing id":    {"input": map[string]any{"name": "x"}},
		"null id":       {"id": nil, "input": map[string]any{"name": "x"}},
		"missing input": {"id": id},
		"null input":    {"id": id, "input": nil},
	} {
		t.Run("required property: "+name, func(t *testing.T) {
			_, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput", map[string]any{"items": []any{item}})
			wantCode(t, r, "request_parse_bad-request")
		})
	}
	t.Run("update with no input", func(t *testing.T) {
		r := a.admin(t, `mutation($id: UUID!) { updateDomain(id: $id) { id } }`, map[string]any{"id": id})
		if len(r.Errors) == 0 {
			t.Fatal("no error")
		}
	})
	t.Run("name rule inside an item", func(t *testing.T) {
		_, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput",
			map[string]any{"items": []any{map[string]any{"id": id, "input": map[string]any{"name": ""}}}})
		wantCode(t, r, "request_validate_bad-request")
	})
	t.Run("NUL in the name of an item", func(t *testing.T) {
		_, r := a.bulk(t, a.env.Admin, "partialBulkUpdateDomain", "PartialBulkUpdateDomainInput",
			map[string]any{"items": []any{map[string]any{"id": id, "input": map[string]any{"name": "a\x00b"}}}})
		wantCode(t, r, "domain_update_bad-request")
	})
}

func TestPartialBulkByAUser(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	for _, o := range []struct{ op, input string }{
		{"partialBulkDeleteDomain", "PartialBulkDeleteDomainInput"},
		{"partialBulkRestoreDomain", "PartialBulkRestoreDomainInput"},
		{"partialBulkPurgeDomain", "PartialBulkPurgeDomainInput"},
	} {
		t.Run(o.op, func(t *testing.T) {
			b, r := a.bulk(t, a.env.User, o.op, o.input, ids(idOf(d)))
			if len(r.Errors) == 0 && (len(b.Successes) != 0 || len(b.Failed) != 1) {
				t.Fatalf("a user changed or skipped a domain: %+v", b)
			}
		})
	}
	got := a.admin(t, `query($id: UUID!) { domain(id: $id) { state } }`, map[string]any{"id": idOf(d)})
	if node(t, got, "domain")["state"] != "READY" {
		t.Errorf("the domain changed: %s", got.Data["domain"])
	}
}

func TestInputLimitsEqualTheGoConstants(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"create": reflect.TypeFor[gen.CreateDomainInput](),
		"update": reflect.TypeFor[gen.UpdateDomainInput](),
	} {
		t.Run(name, func(t *testing.T) {
			tag := func(field string) string {
				f, ok := typ.FieldByName(field)
				if !ok {
					t.Fatalf("no %s field", field)
				}
				return f.Tag.Get("validate")
			}
			if got := tag("Name"); !strings.Contains(got, "min=1") || !strings.Contains(got, "max="+strconv.Itoa(entity.MaxDomainNameLength)) {
				t.Errorf("name tag %q, want min=1 and max=%d (entity.MaxDomainNameLength)", got, entity.MaxDomainNameLength)
			}
			if got := tag("Description"); !strings.Contains(got, "max="+strconv.Itoa(domain.MaxDescriptionLength)) {
				t.Errorf("description tag %q, want max=%d (domain.MaxDescriptionLength)", got, domain.MaxDescriptionLength)
			}
		})
	}
}
