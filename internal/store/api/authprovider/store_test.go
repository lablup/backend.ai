package authproviderstore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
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
		Kinds:     authplugintest.Register(t, authplugintest.FakeCredential{}, authplugintest.FakeRedirect{}),
		Secrets:   secrets,
		Switcher:  sw,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{
		store: store, pool: pool, switcher: sw,
		admin: ctxOf(addUser(t, pool), rbac.Superadmin), user: ctxOf(addUser(t, pool), rbac.User),
		mon: ctxOf(addUser(t, pool), rbac.Monitor),
	}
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
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM auth_providers WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil || stored == "" || strings.Contains(stored, bindPassword) {
		t.Errorf("stored secret = %q, %v, want it encrypted", stored, err)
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
		_, checks["enable type"] = e.store.EnableType(ctx, authplugintest.FakeRedirectName)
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
	if err != nil || len(list) != 2 {
		t.Fatalf("Types() = %+v, %v", list, err)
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
