package authproviderstore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	authproviderstore "github.com/lablup/backend.ai/internal/store/api/authprovider"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type switcher struct{ enabled map[entityext.Name]bool }

func (s *switcher) ListsAll(context.Context) (bool, error) { return true, nil }

func (s *switcher) Enable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = true
	return entityext.State{Name: name, Enabled: true}, nil
}

func (s *switcher) Disable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = false
	return entityext.State{Name: name, Enabled: false}, nil
}

func ctxOf(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func addUser(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ($1::text, 'ready') RETURNING id),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text || '@example.com', d.id, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM d, rp, sp
		RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

type env struct {
	store       *authproviderstore.Store
	pool        *pgxpool.Pool
	switcher    *switcher
	admin, user context.Context
	mon         context.Context
	// domainAdmin is a user that holds every permission on the login methods in its domain.
	domainAdmin context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	sw := &switcher{enabled: map[entityext.Name]bool{}}
	store, err := authproviderstore.New(authproviderstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     dropAudit{},
		Graph:     graph.New(),
		Positions: writepos.New(),
		Kinds:     authplugintest.Register(t, authplugintest.FakeCredential{}, authplugintest.FakeRedirect{}, webhook.Provider{}),
		Secrets:   secrets,
		Switcher:  sw,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{
		store: store, pool: pool, switcher: sw,
		admin: ctxOf(addUser(t, pool), rbac.Superadmin), user: ctxOf(addUser(t, pool), rbac.User),
		mon: ctxOf(addUser(t, pool), rbac.Monitor), domainAdmin: ctxOf(addDomainAdmin(t, pool), rbac.User),
	}
}

// addDomainAdmin makes a user with a role of its domain that holds every permission on the login
// methods: the global entity still refuses it.
func addDomainAdmin(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	user := addUser(t, pool)
	ctx := t.Context()
	var domain uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT domain_id FROM users WHERE id = $1`, user.UUID()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('domain', $1) ON CONFLICT DO NOTHING`, domain); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('domain-admin-'||gen_random_uuid()::text, 'custom', 'ready', 'domain', $1) RETURNING id`, domain).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, p := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate} {
		if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'auth_provider', $2, true)`, role, int16(p)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	return user
}

// addProject inserts a project in the domain of a new user and returns its id.
func addProject(t *testing.T, e env) entity.ProjectID {
	t.Helper()
	owner := addUser(t, e.pool)
	policy := "pp" + uuid.Must(uuid.NewV7()).String()[24:]
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		SELECT domain_id, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3 FROM users WHERE id = $1 RETURNING id`, owner.UUID(), policy, policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id)
}

const bindPassword = "super-secret-bind-password"

func credentialInput(slug string) authprovider.CreateInput {
	return authprovider.CreateInput{
		Slug: slug, Kind: string(authplugintest.FakeCredentialName), Name: slug,
		Settings: authplugintest.FakeCredentialSettings(map[string]string{"alice": "pw"}),
		Secret:   json.RawMessage(`{"bind_password":"` + bindPassword + `"}`),
	}
}

func errcodeIs(err error, kind errcode.Kind) bool {
	k, ok := errcode.KindOf(err)
	return ok && k == kind
}

func TestCreateGetKeepsTheSecretOut(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	if !created.Enabled || created.Provisioning != authprovider.ProvisioningDeny || created.RoleCap != authprovider.RoleUser {
		t.Fatalf("created = %+v, want the defaults", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SecretFields) != 1 || got.SecretFields[0] != "bind_password" {
		t.Errorf("SecretFields = %v", got.SecretFields)
	}
	for _, v := range []authprovider.Instance{created, got} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), bindPassword) {
			t.Errorf("a response holds the secret: %s", raw)
		}
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM auth_providers WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil || stored == "" {
		t.Errorf("stored secret = %q, %v, want it stored", stored, err)
	}
	res, err := e.store.GlobalSearch(e.admin, authprovider.SearchInput{})
	if err != nil || res.Total < 2 {
		t.Fatalf("GlobalSearch() = %+v, %v, want the built-in row and the new one", res, err)
	}
	for _, v := range res.Items {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), bindPassword) {
			t.Errorf("a search item holds the secret: %s", raw)
		}
	}
}

func TestNonAdminIsRefused(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	name := "x"
	for who, ctx := range map[string]context.Context{"user": e.user, "monitor": e.mon} {
		checks := map[string]error{}
		_, checks["create"] = e.store.Create(ctx, credentialInput("by-"+who))
		_, checks["update"] = e.store.Update(ctx, created.ID, authprovider.UpdateInput{Name: &name})
		_, checks["purge"] = e.store.Purge(ctx, created.ID)
		_, checks["test"] = e.store.TestTarget(ctx, created.ID)
		if who == "user" {
			_, checks["get"] = e.store.Get(ctx, created.ID)
			_, checks["search"] = e.store.GlobalSearch(ctx, authprovider.SearchInput{})
		}
		for op, err := range checks {
			if !errcodeIs(err, errcode.Forbidden) {
				t.Errorf("%s by a %s = %v, want Forbidden", op, who, err)
			}
		}
	}
}

func TestTheBuiltinPasswordInstance(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.GlobalSearch(e.admin, authprovider.SearchInput{Filter: authprovider.Filter{Slug: &query.StringFilter{Equals: ptr("password")}}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("the built-in row = %+v, %v", res, err)
	}
	builtin := res.Items[0]
	if _, err := e.store.Purge(e.admin, builtin.ID); !errcodeIs(err, errcode.Conflict) {
		t.Errorf("Purge() = %v, want Conflict", err)
	}
	bulk, err := e.store.PartialBulkPurge(e.admin, []entity.AuthProviderID{builtin.ID})
	if err != nil || len(bulk.Failed) != 1 {
		t.Errorf("PartialBulkPurge() = %+v, %v, want a failure", bulk, err)
	}
	off := false
	got, err := e.store.Update(e.admin, builtin.ID, authprovider.UpdateInput{Enabled: &off})
	if err != nil || got.Enabled {
		t.Errorf("disabling = %+v, %v", got, err)
	}
	for name, in := range map[string]authprovider.CreateInput{
		"the slug": func() authprovider.CreateInput { in := credentialInput("password"); return in }(),
		"the kind": func() authprovider.CreateInput { in := credentialInput("other"); in.Kind = "password"; return in }(),
	} {
		if _, err := e.store.Create(e.admin, in); err == nil {
			t.Errorf("create with %s of the built-in instance is accepted", name)
		}
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	admin := authprovider.RoleAdmin
	bad := credentialInput("capped")
	bad.CreateRole = &admin
	if _, err := e.store.Create(e.admin, bad); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("role_cap user with create_role admin = %v, want InvalidInput", err)
	}
	unknown := credentialInput("tape")
	unknown.Kind = "tape"
	if _, err := e.store.Create(e.admin, unknown); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("an unknown kind = %v, want InvalidInput", err)
	}
	badSettings := credentialInput("bad")
	badSettings.Settings = json.RawMessage(`{"users":1}`)
	if _, err := e.store.Create(e.admin, badSettings); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("invalid settings = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.admin, credentialInput("taken")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, credentialInput("taken")); !errcodeIs(err, errcode.Conflict) {
		t.Errorf("a repeated slug = %v, want Conflict", err)
	}
}

// An instance of the kind webhook needs its signing secret, whether it is given at the create or
// removed by an update.
func TestAWebhookInstanceNeedsItsSigningSecret(t *testing.T) {
	e := newEnv(t)
	in := authprovider.CreateInput{Slug: "hook", Kind: "webhook", Name: "hook", Settings: json.RawMessage(`{"url":"https://hook.example/auth"}`)}
	if _, err := e.store.Create(e.admin, in); !errcodeIs(err, errcode.InvalidInput) {
		t.Fatalf("a webhook instance with no secret = %v, want InvalidInput", err)
	}
	in.Secret = json.RawMessage(`{"signing_secret":"k"}`)
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	remove := authprovider.UpdateInput{Secret: json.RawMessage(`{"signing_secret":null}`)}
	if _, err := e.store.Update(e.admin, created.ID, remove); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("removing the signing secret = %v, want InvalidInput", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestUpdateMergesTheSecretAndReplacesGroupProjects(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{Secret: json.RawMessage(`{"bind_password":null}`)})
	if err != nil || len(got.SecretFields) != 0 {
		t.Fatalf("remove the secret = %+v, %v", got, err)
	}
	var stored *string
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM auth_providers WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil || stored != nil {
		t.Errorf("a row with no secret key stores NULL: %v, %v", stored, err)
	}
	claim := "groups"
	got, err = e.store.Update(e.admin, created.ID, authprovider.UpdateInput{GroupClaim: patch.Set(claim), Name: ptr("renamed")})
	if err != nil || got.Name != "renamed" || got.GroupClaim == nil || *got.GroupClaim != claim {
		t.Fatalf("update = %+v, %v", got, err)
	}
	got, err = e.store.Update(e.admin, created.ID, authprovider.UpdateInput{GroupClaim: patch.Null[string]()})
	if err != nil || got.GroupClaim != nil {
		t.Errorf("null group claim = %+v, %v", got, err)
	}
	role := authprovider.RoleAdmin
	if _, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{CreateRole: patch.Set(string(role))}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a create role above the cap = %v, want InvalidInput", err)
	}
}

func TestPurgeRemovesTheRow(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a purged instance = %v, want NotFound", err)
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, credentialInput("alpha")); err != nil {
		t.Fatal(err)
	}
	other := credentialInput("beta")
	other.Kind = string(authplugintest.FakeRedirectName)
	other.Settings = authplugintest.FakeRedirectSettings("https://idp.example/authorize", false)
	other.Secret = nil
	if _, err := e.store.Create(e.admin, other); err != nil {
		t.Fatal(err)
	}
	kind := string(authplugintest.FakeRedirectName)
	cases := map[string]struct {
		filter authprovider.Filter
		want   []string
	}{
		"kind":         {authprovider.Filter{Kind: &query.StringFilter{Equals: &kind}}, []string{"beta"}},
		"slug":         {authprovider.Filter{Slug: &query.StringFilter{Equals: ptr("alpha")}}, []string{"alpha"}},
		"provisioning": {authprovider.Filter{Slug: &query.StringFilter{In: []string{"alpha", "beta"}}, Provisioning: &query.EnumFilter[string]{Equals: ptr("deny")}}, []string{"alpha", "beta"}},
	}
	for name, c := range cases {
		res, err := e.store.GlobalSearch(e.admin, authprovider.SearchInput{
			Filter: c.filter,
			Order:  []query.Order[authprovider.OrderField]{{Field: authprovider.OrderName, Direction: query.Asc}},
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got []string
		for _, v := range res.Items {
			got = append(got, v.Slug)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestTestTargetGivesTheDecryptedSecret(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.TestTarget(e.admin, created.ID)
	if err != nil || got.Slug != "corp" || !strings.Contains(string(got.Secret), bindPassword) {
		t.Errorf("TestTarget() = %+v, %v", got, err)
	}
	missing := entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.TestTarget(e.admin, missing); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a missing instance = %v, want NotFound", err)
	}
}

func TestTypes(t *testing.T) {
	e := newEnv(t)
	list, err := e.store.Types(e.admin)
	if err != nil {
		t.Fatal(err)
	}
	// The kinds newEnv registers: the two fakes and webhook.
	got := make([]string, 0, len(list))
	for _, d := range list {
		got = append(got, string(d.Name))
	}
	slices.Sort(got)
	want := []string{string(authplugintest.FakeCredentialName), string(authplugintest.FakeRedirectName), "webhook"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("Types() = %v, want %v", got, want)
	}
	if _, err := e.store.DisableType(e.admin, authplugintest.FakeRedirectName); err != nil || e.switcher.enabled[authplugintest.FakeRedirectName] {
		t.Errorf("DisableType() = %v", err)
	}
	if _, err := e.store.EnableType(e.admin, authplugintest.FakeRedirectName); err != nil || !e.switcher.enabled[authplugintest.FakeRedirectName] {
		t.Errorf("EnableType() = %v", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := authproviderstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestRowsFillTheSearchPage(t *testing.T) {
	e := newEnv(t)
	if authproviderstore.FillerOf(e.store) == nil {
		t.Fatal("the rows of the search are not a Filler")
	}
}

// A user that holds every permission on the login methods in its domain is refused, and a monitor
// reads as a superadmin does.
func TestDomainAdminIsRefusedAndMonitorReads(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, credentialInput("corp"))
	if err != nil {
		t.Fatal(err)
	}
	name := "x"
	checks := map[string]error{}
	_, checks["create"] = e.store.Create(e.domainAdmin, credentialInput("by-domain-admin"))
	_, checks["get"] = e.store.Get(e.domainAdmin, created.ID)
	_, checks["search"] = e.store.GlobalSearch(e.domainAdmin, authprovider.SearchInput{})
	_, checks["update"] = e.store.Update(e.domainAdmin, created.ID, authprovider.UpdateInput{Name: &name})
	_, checks["purge"] = e.store.Purge(e.domainAdmin, created.ID)
	_, checks["test"] = e.store.TestTarget(e.domainAdmin, created.ID)
	for op, err := range checks {
		if !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("%s by a domain admin = %v, want Forbidden", op, err)
		}
	}
	if _, err := e.store.Get(e.mon, created.ID); err != nil {
		t.Errorf("Get() by a monitor: %v", err)
	}
	if res, err := e.store.GlobalSearch(e.mon, authprovider.SearchInput{}); err != nil || res.Total < 2 {
		t.Errorf("GlobalSearch() by a monitor = %+v, %v", res, err)
	}
}

func projectsOf(t *testing.T, e env, id entity.AuthProviderID) []authprovider.GroupProject {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return got.GroupProjects
}

func TestGroupProjectsAreReplacedAsAWhole(t *testing.T) {
	e := newEnv(t)
	a, b := addProject(t, e), addProject(t, e)
	in := credentialInput("corp")
	in.GroupProjects = []authprovider.GroupProject{{Group: "dev", ProjectID: a}, {Group: "ops", ProjectID: b}}
	created, err := e.store.Create(e.admin, in)
	if err != nil || len(created.GroupProjects) != 2 {
		t.Fatalf("Create() = %+v, %v", created, err)
	}
	only := []authprovider.GroupProject{{Group: "qa", ProjectID: b}}
	got, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{GroupProjects: &only})
	if err != nil || len(got.GroupProjects) != 1 || got.GroupProjects[0].Group != "qa" {
		t.Fatalf("a new list replaces the old = %+v, %v", got.GroupProjects, err)
	}
	if left := projectsOf(t, e, created.ID); len(left) != 1 || left[0].Group != "qa" {
		t.Errorf("stored = %+v, want the qa pair only", left)
	}
	if _, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{Name: ptr("renamed")}); err != nil {
		t.Fatal(err)
	}
	if left := projectsOf(t, e, created.ID); len(left) != 1 {
		t.Errorf("an update that leaves the list out keeps it: %+v", left)
	}
	none := []authprovider.GroupProject{}
	if got, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{GroupProjects: &none}); err != nil || len(got.GroupProjects) != 0 {
		t.Errorf("an empty list clears the pairs = %+v, %v", got.GroupProjects, err)
	}
}

func TestAMissingIDNamesWhatIsMissing(t *testing.T) {
	e := newEnv(t)
	missing := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	in := credentialInput("corp")
	in.GroupProjects = []authprovider.GroupProject{{Group: "dev", ProjectID: missing}}
	if _, err := e.store.Create(e.admin, in); !errcodeIs(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "project") {
		t.Errorf("a project that does not exist = %v, want InvalidInput naming the project", err)
	}
	created, err := e.store.Create(e.admin, credentialInput("plain"))
	if err != nil {
		t.Fatal(err)
	}
	domain := patch.Set(entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
	if _, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{CreateDomainID: domain}); !errcodeIs(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "create_domain_id") {
		t.Errorf("a domain that does not exist = %v, want InvalidInput naming create_domain_id", err)
	}
	policy := patch.Set(entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7())))
	if _, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{CreateResourcePolicyID: policy}); !errcodeIs(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "create_resource_policy_id") {
		t.Errorf("a policy that does not exist = %v, want InvalidInput naming create_resource_policy_id", err)
	}
}

func TestTheRoleCapAndTheCreateRoleStayConsistent(t *testing.T) {
	e := newEnv(t)
	admin := authprovider.RoleAdmin
	in := credentialInput("capped")
	in.RoleCap, in.CreateRole = authprovider.RoleAdmin, &admin
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	lower := authprovider.RoleUser
	if _, err := e.store.Update(e.admin, created.ID, authprovider.UpdateInput{RoleCap: &lower}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a cap below the stored create_role = %v, want InvalidInput", err)
	}
	plain, err := e.store.Create(e.admin, credentialInput("plain"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []authprovider.UpdateItem{
		{ID: plain.ID, Input: authprovider.UpdateInput{CreateRole: patch.Set(authprovider.RoleAdmin)}},
		{ID: created.ID, Input: authprovider.UpdateInput{Name: ptr("renamed")}},
	})
	if err != nil || len(res.Failed) != 1 || res.Failed[0].ID != plain.ID || len(res.Successes) != 1 {
		t.Fatalf("PartialBulkUpdate() = %+v, %v, want the cap violation in Failed", res, err)
	}
	if !errcodeIs(res.Failed[0].Err, errcode.InvalidInput) {
		t.Errorf("the failure = %v, want InvalidInput", res.Failed[0].Err)
	}
}

func TestTheBuiltinInstanceTakesOnlyNameRankAndEnabled(t *testing.T) {
	e := newEnv(t)
	res, err := e.store.GlobalSearch(e.admin, authprovider.SearchInput{Filter: authprovider.Filter{Slug: &query.StringFilter{Equals: ptr("password")}}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("the built-in row = %+v, %v", res, err)
	}
	id := res.Items[0].ID
	rank := int32(7)
	if got, err := e.store.Update(e.admin, id, authprovider.UpdateInput{Name: ptr("Password login"), Rank: &rank}); err != nil || got.Rank != 7 {
		t.Errorf("name and rank = %+v, %v", got, err)
	}
	capRole := authprovider.RoleAdmin
	if _, err := e.store.Update(e.admin, id, authprovider.UpdateInput{RoleCap: &capRole}); !errcodeIs(err, errcode.Conflict) {
		t.Errorf("a role cap = %v, want Conflict", err)
	}
	bulk, err := e.store.PartialBulkUpdate(e.admin, []authprovider.UpdateItem{{ID: id, Input: authprovider.UpdateInput{GroupClaim: patch.Set("groups")}}})
	if err != nil || len(bulk.Failed) != 1 {
		t.Errorf("PartialBulkUpdate() = %+v, %v, want the item in Failed", bulk, err)
	}
	for name, in := range map[string]authprovider.CreateInput{
		"the slug": credentialInput("password"),
		"the kind": func() authprovider.CreateInput { in := credentialInput("other"); in.Kind = "password"; return in }(),
	} {
		if _, err := e.store.Create(e.admin, in); !errcodeIs(err, errcode.Conflict) {
			t.Errorf("create with %s of the built-in instance = %v, want Conflict", name, err)
		}
	}
}
