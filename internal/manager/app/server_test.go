package app_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// bearerAuth authenticates a request that carries a bearer token: "admin" is a superadmin,
// "user" a user with no permission, anything else is refused.
type bearerAuth struct{ admin, user entity.UserID }

func (a bearerAuth) Authenticate(r *http.Request) (requestctx.ActorUser, error) {
	switch r.Header.Get("Authorization") {
	case "Bearer admin":
		return requestctx.ActorUser{ID: a.admin, Role: rbac.Superadmin}, nil
	case "Bearer user":
		return requestctx.ActorUser{ID: a.user, Role: rbac.User}, nil
	}
	return requestctx.ActorUser{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("unknown token")
}

// startedServer runs the production assembly on a test database with a standby that no
// server answers, so the write positions middleware is in the chain. It returns the base
// URL of the server.
func startedServer(t *testing.T) string {
	t.Helper()
	return startedServerOn(t, migrationtest.New(t))
}

// startedServerOn is startedServer on the database of pool.
func startedServerOn(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	return startedServerAs(t, pool, bearerAuth{
		admin: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		user:  entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
	})
}

// startedServerAs is startedServerOn with the authenticator of the test.
func startedServerAs(t *testing.T, pool *pgxpool.Pool, auth middleware.Authenticator) string {
	t.Helper()
	return startedServerWith(t, pool, app.Options{Authenticator: auth})
}

// startedServerWith is startedServerOn with the options of the test.
func startedServerWith(t *testing.T, pool *pgxpool.Pool, o app.Options) string {
	t.Helper()
	o.ListenAddr = "127.0.0.1:0"
	o.Postgres = db.Options{
		URL:                    dbtest.URL(t, pool),
		StandbyURL:             unreachableURL,
		StandbyApplicationName: "standby-1",
		StandbyProbeInterval:   time.Second,
	}
	c, err := o.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(t.Context()) })
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String()
}

type reply struct {
	status int
	body   map[string]any
}

// client sends the requests of a test with a bearer token.
type client struct {
	t     *testing.T
	token string
}

func as(t *testing.T, token string) client { return client{t: t, token: token} }

func (c client) do(method, url, body string) reply {
	t, token := c.t, c.token
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := reply{status: resp.StatusCode}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("body %q is not JSON: %v", raw, err)
		}
	}
	return out
}

func wantStatus(t *testing.T, step string, r reply, status int) {
	t.Helper()
	if r.status != status {
		t.Fatalf("%s: status = %d, want %d, body %v", step, r.status, status, r.body)
	}
}

// The server built by New and Start takes each domain request through the router, the
// authentication and write positions middleware, the REST handler and the store.
func TestServerServesTheDomainLifecycle(t *testing.T) {
	t.Parallel()
	base := startedServer(t)
	domains := base + app.APIPrefix + "/v2/domains"

	r := as(t, "admin").do(http.MethodPost, domains, `{"name":"served","description":"first"}`)
	wantStatus(t, "create", r, http.StatusCreated)
	id, _ := r.body["id"].(string)
	if id == "" || r.body["name"] != "served" {
		t.Fatalf("create body = %v", r.body)
	}
	one := domains + "/" + id

	r = as(t, "admin").do(http.MethodGet, one, "")
	wantStatus(t, "get", r, http.StatusOK)
	if r.body["name"] != "served" || r.body["state"] != "ready" {
		t.Errorf("get body = %v", r.body)
	}

	r = as(t, "admin").do(http.MethodPost, domains+"/search", `{}`)
	wantStatus(t, "search", r, http.StatusOK)
	if items, _ := r.body["items"].([]any); len(items) == 0 {
		t.Errorf("search body = %v, want the created domain", r.body)
	}

	r = as(t, "admin").do(http.MethodPatch, one, `{"description":"changed"}`)
	wantStatus(t, "update", r, http.StatusOK)
	if r.body["description"] != "changed" {
		t.Errorf("update body = %v", r.body)
	}

	r = as(t, "admin").do(http.MethodPost, one+"/delete", "")
	wantStatus(t, "soft delete", r, http.StatusOK)
	if r.body["state"] != "deleted" {
		t.Errorf("soft delete body = %v", r.body)
	}
	r = as(t, "admin").do(http.MethodPost, one+"/restore", "")
	wantStatus(t, "restore", r, http.StatusOK)
	if r.body["state"] != "ready" {
		t.Errorf("restore body = %v", r.body)
	}

	wantStatus(t, "delete before purge", as(t, "admin").do(http.MethodPost, one+"/delete", ""), http.StatusOK)
	wantStatus(t, "purge", as(t, "admin").do(http.MethodPost, one+"/purge", ""), http.StatusAccepted)
}

func TestServerRefusesACallerWithoutPermission(t *testing.T) {
	t.Parallel()
	base := startedServer(t)
	domains := base + app.APIPrefix + "/v2/domains"
	wantStatus(t, "no token", as(t, "").do(http.MethodPost, domains, `{"name":"x"}`), http.StatusUnauthorized)
	wantStatus(t, "unknown token", as(t, "nobody").do(http.MethodPost, domains, `{"name":"x"}`), http.StatusUnauthorized)
	wantStatus(t, "user", as(t, "user").do(http.MethodPost, domains, `{"name":"x"}`), http.StatusForbidden)
}

func TestServerServesTheDomainOverGraphQL(t *testing.T) {
	t.Parallel()
	base := startedServer(t)
	gql := base + app.APIPrefix + "/admin/gql"
	post := func(query string) reply {
		b, err := json.Marshal(map[string]any{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		r := as(t, "admin").do(http.MethodPost, gql, string(b))
		wantStatus(t, query, r, http.StatusOK)
		if r.body["errors"] != nil {
			t.Fatalf("%s: errors = %v", query, r.body["errors"])
		}
		return r
	}
	r := post(`mutation { adminCreateDomain(input: {name: "gql"}) { id name } }`)
	data, _ := r.body["data"].(map[string]any)
	created, _ := data["adminCreateDomain"].(map[string]any)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("create data = %v", data)
	}
	r = post(`{ node(id: "` + id + `") { ... on Domain { name } } }`)
	data, _ = r.body["data"].(map[string]any)
	got, _ := data["node"].(map[string]any)
	if got["name"] != "gql" {
		t.Errorf("domain = %v, want the created domain", got)
	}
}

// The REST route and the GraphQL fields of the transition history are served by the
// assembly and read the store.
func TestServerServesTheTransitionHistory(t *testing.T) {
	t.Parallel()
	base := startedServer(t)
	r := as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/transition-history/search/cursor", `{}`)
	wantStatus(t, "history search", r, http.StatusOK)
	if _, ok := r.body["edges"].([]any); !ok {
		t.Errorf("history search body = %v, want a connection", r.body)
	}
	wantStatus(t, "history search as user", as(t, "user").do(http.MethodPost, base+app.APIPrefix+"/v2/transition-history/search/cursor", `{}`), http.StatusForbidden)

	b, err := json.Marshal(map[string]any{"query": `{ adminTransitionHistoryConnection { edges { cursor } pageInfo { hasNextPage } } }`})
	if err != nil {
		t.Fatal(err)
	}
	g := as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
	wantStatus(t, "history over GraphQL", g, http.StatusOK)
	if g.body["errors"] != nil {
		t.Errorf("history over GraphQL: errors = %v", g.body["errors"])
	}
}

// The domain and container registry relations are served by both APIs.
func TestServerServesTheRegistryRelations(t *testing.T) {
	t.Parallel()
	base := startedServer(t)
	missing := uuid.Must(uuid.NewV7()).String()
	r := as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/domain-container-registries/partial-bulk-link", `{"items":[{"domain_id":"`+missing+`","container_registry_id":"`+missing+`"}]}`)
	wantStatus(t, "link", r, http.StatusOK)
	if failed, _ := r.body["failed"].([]any); len(failed) != 1 {
		t.Errorf("link body = %v, want the one pair in failed", r.body)
	}
	r = as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/domain-container-registries/partial-bulk-unlink", `{"items":[{"domain_id":"`+missing+`","container_registry_id":"`+missing+`"}]}`)
	wantStatus(t, "unlink", r, http.StatusOK)
	if failed, _ := r.body["failed"].([]any); len(failed) != 1 {
		t.Errorf("unlink body = %v, want the one pair in failed", r.body)
	}
	pair := `{"domain_id":"` + missing + `","container_registry_id":"` + missing + `"}`
	wantStatus(t, "single link", as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/domain-container-registries/link", pair), http.StatusNotFound)
	wantStatus(t, "single unlink", as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/v2/domain-container-registries/unlink", pair), http.StatusNotFound)
	wantStatus(t, "single link as user", as(t, "user").do(http.MethodPost, base+app.APIPrefix+"/v2/domain-container-registries/link", pair), http.StatusForbidden)

	// Over GraphQL the single mutations and the `node` of a relation reach the store.
	gql := func(query string) reply {
		b, err := json.Marshal(map[string]any{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		r := as(t, "admin").do(http.MethodPost, base+app.APIPrefix+"/admin/gql", string(b))
		wantStatus(t, query, r, http.StatusOK)
		return r
	}
	ends := `{domainId: "` + missing + `", containerRegistryId: "` + missing + `"}`
	for _, field := range []string{"linkDomainContainerRegistry", "unlinkDomainContainerRegistry"} {
		r = gql(`mutation { ` + field + `(input: ` + ends + `) { domainId } }`)
		errs, _ := r.body["errors"].([]any)
		if len(errs) != 1 {
			t.Errorf("%s of a missing pair: body = %v, want one not found error", field, r.body)
		}
	}
	id := base64.StdEncoding.EncodeToString([]byte("DomainContainerRegistry:" + missing + ":" + missing))
	r = gql(`{ node(id: "` + id + `") { id } }`)
	if data, _ := r.body["data"].(map[string]any); r.body["errors"] != nil || data["node"] != nil {
		t.Errorf("node of a relation that is not linked: body = %v, want null", r.body)
	}
}

// The lists and the searches of the relations, and the relation filter of the domain search,
// are served by both APIs.
func TestServerServesTheRegistryRelationLists(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	base := startedServerOn(t, pool)
	registry := func(name string) string {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), `WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id) INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id`, name, "https://"+name+".example.com").Scan(&id); err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if err := graph.New().ProvisionGlobal(t.Context(), tx, entity.NewID[entity.ContainerRegistryNamespaceKind](id).Runtime()); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	api := base + app.APIPrefix
	create := func(name string) string {
		t.Helper()
		r := as(t, "admin").do(http.MethodPost, api+"/v2/domains", `{"name":"`+name+`"}`)
		wantStatus(t, "create "+name, r, http.StatusCreated)
		id, _ := r.body["id"].(string)
		return id
	}
	linked, bare := create("linked"), create("bare")
	reg := registry("reg")
	wantStatus(t, "link", as(t, "admin").do(http.MethodPost, api+"/v2/domain-container-registries/link", `{"domain_id":"`+linked+`","container_registry_id":"`+reg+`"}`), http.StatusOK)

	r := as(t, "admin").do(http.MethodPost, api+"/v2/domain-container-registries/search", `{"filter":{"domain_id":{"equals":"`+linked+`"}}}`)
	wantStatus(t, "REST search of the relations", r, http.StatusOK)
	if items, _ := r.body["items"].([]any); len(items) != 1 || r.body["total_count"] != float64(1) {
		t.Errorf("REST search body = %v, want the one relation", r.body)
	}
	wantStatus(t, "REST search of the relations as user", as(t, "user").do(http.MethodPost, api+"/v2/domain-container-registries/search", `{}`), http.StatusForbidden)

	r = as(t, "admin").do(http.MethodPost, api+"/v2/domains/search", `{"filter":{"container_registries":{"exists":true}}}`)
	wantStatus(t, "REST domain search by the relation", r, http.StatusOK)
	if items, _ := r.body["items"].([]any); len(items) != 1 {
		t.Errorf("REST domain search body = %v, want the domain with a relation", r.body)
	}
	r = as(t, "admin").do(http.MethodPost, api+"/v2/domains/search", `{"filter":{"container_registries":{"some":{}}}}`)
	wantStatus(t, "REST domain search with an empty some", r, http.StatusBadRequest)

	gql := func(query string) reply {
		t.Helper()
		b, err := json.Marshal(map[string]any{"query": query})
		if err != nil {
			t.Fatal(err)
		}
		r := as(t, "admin").do(http.MethodPost, api+"/admin/gql", string(b))
		wantStatus(t, query, r, http.StatusOK)
		if r.body["errors"] != nil {
			t.Fatalf("%s: errors = %v", query, r.body["errors"])
		}
		return r
	}
	r = gql(`{ adminDomains(filter: {name: {startsWith: "b"}}) { items { name containerRegistries { totalCount items { domainId containerRegistryId } } } }
		other: adminDomains(filter: {containerRegistries: {some: {containerRegistryId: {equals: "` + reg + `"}}}}) { items { name } }
		adminDomainContainerRegistries { totalCount items { domainId } } }`)
	data, _ := r.body["data"].(map[string]any)
	page, _ := data["adminDomainContainerRegistries"].(map[string]any)
	if page["totalCount"] != float64(1) {
		t.Errorf("adminDomainContainerRegistries = %v, want one relation", page)
	}
	other, _ := data["other"].(map[string]any)
	if items, _ := other["items"].([]any); len(items) != 1 {
		t.Errorf("domain search by the relation = %v, want the linked domain", other)
	}
	r = gql(`{ adminDomains { items { name containerRegistries { totalCount items { containerRegistryId } } } } }`)
	data, _ = r.body["data"].(map[string]any)
	domains, _ := data["adminDomains"].(map[string]any)
	counts := map[string]float64{}
	items, _ := domains["items"].([]any)
	for _, it := range items {
		d, _ := it.(map[string]any)
		regs, _ := d["containerRegistries"].(map[string]any)
		name, _ := d["name"].(string)
		counts[name], _ = regs["totalCount"].(float64)
	}
	if counts["linked"] != 1 || counts["bare"] != 0 {
		t.Errorf("containerRegistries of the domains = %v, want linked 1 and bare 0 (%s %s)", counts, linked, bare)
	}
}
