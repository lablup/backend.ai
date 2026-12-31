package credentialstore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	credentialstore "github.com/lablup/backend.ai/internal/store/api/credential"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// suffix is the random tail of a UUIDv7, which differs between rows made in the same
// second. The head of it is the timestamp.
func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	store       *credentialstore.Store
	pool        *pgxpool.Pool
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	store, err := credentialstore.New(credentialstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Secrets:  secrets,
		Wakeup:   dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func basicInput(name string) credential.CreateInput {
	return credential.CreateInput{
		Name: name, Type: credential.KindBasic,
		Settings: json.RawMessage(`{"username":"robot"}`), Secret: json.RawMessage(`{"password":"hunter2"}`),
	}
}

// insertRegistry adds a server of the type with its graph node.
func insertRegistry(t *testing.T, e env, typ string) entity.ContainerRegistryID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO container_registries (registry_name, url, type) VALUES ($1, 'https://x', $2) RETURNING id`,
		"r-"+suffix(), typ).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rid := entity.NewID[entity.ContainerRegistryKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, rid.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return rid
}

func TestCreateAndGetNeverReturnTheSecret(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, basicInput("robot"))
	if err != nil {
		t.Fatal(err)
	}
	if v.State != lifecycle.StateReady || v.RegistryID != nil || !slices.Equal(v.SecretFields, []string{"password"}) {
		t.Errorf("created = %+v", v)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || got.ID != v.ID || got.Type != credential.KindBasic || string(got.Settings.JSON()) != `{"username":"robot"}` {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM credentials WHERE id = $1`, v.ID.UUID()).Scan(&stored); err != nil || stored == "" {
		t.Fatalf("stored secret = %q, %v", stored, err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	bad := basicInput("bad")
	bad.Type = "oauth"
	if _, err := e.store.Create(e.admin, bad); err == nil {
		t.Error("an unknown kind is invalid input")
	}
	bad = basicInput("bad")
	bad.Secret = json.RawMessage(`{}`)
	if _, err := e.store.Create(e.admin, bad); err == nil {
		t.Error("a secret without its field is invalid input")
	}
	if _, err := e.store.Create(e.user, basicInput("by-user")); err == nil {
		t.Error("a user with no permission cannot create")
	}
}

func TestUpdateMergesTheSecret(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, credential.CreateInput{
		Name: "aws", Type: credential.KindAWSKey,
		Settings: json.RawMessage(`{"access_key_id":"AKIA"}`), Secret: json.RawMessage(`{"secret_access_key":"s","session_token":"t"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.SecretFields, []string{"secret_access_key", "session_token"}) {
		t.Fatalf("fields = %v", v.SecretFields)
	}
	got, err := e.store.Update(e.admin, v.ID, credential.UpdateInput{Name: patch.Set("renamed"), Secret: json.RawMessage(`{"session_token":null}`)})
	if err != nil || got.Name != "renamed" || !slices.Equal(got.SecretFields, []string{"secret_access_key"}) {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := e.store.Update(e.admin, v.ID, credential.UpdateInput{Secret: json.RawMessage(`{"secret_access_key":null}`)}); err == nil {
		t.Error("a field the kind needs cannot be cleared")
	}
	if _, err := e.store.Update(e.user, v.ID, credential.UpdateInput{Name: patch.Set("x")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
}

func TestPurgeRequest(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, basicInput("gone"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Purge(e.admin, v.ID)
	if err != nil || got.DesiredState != lifecycle.DesiredPurged || got.State != lifecycle.StateReady {
		t.Fatalf("Purge() = %+v, %v", got, err)
	}
	if again, err := e.store.Purge(e.admin, v.ID); err != nil || again.DesiredState != lifecycle.DesiredPurged {
		t.Errorf("a repeated request returns the same credential: %+v, %v", again, err)
	}
	if _, err := e.store.Update(e.admin, v.ID, credential.UpdateInput{Name: patch.Set("x")}); err == nil {
		t.Error("a credential whose purge is requested is a conflict")
	}
	if _, err := e.store.Purge(e.user, v.ID); err == nil {
		t.Error("a user with no permission cannot purge")
	}
	res, err := e.store.PartialBulkPurge(e.admin, []entity.CredentialID{v.ID, entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Errorf("PartialBulkPurge() = %+v, %v", res, err)
	}
}

func TestLinkAndUnlink(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, basicInput("login"))
	if err != nil {
		t.Fatal(err)
	}
	harbor := insertRegistry(t, e, "harbor2")
	ecr := insertRegistry(t, e, "ecr")
	if _, err := e.store.Link(e.admin, credential.Link{CredentialID: v.ID, RegistryID: ecr}); err == nil {
		t.Error("a server of a type that does not take the kind is invalid input")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("kind = %v, want InvalidInput", k)
	}
	link := credential.Link{CredentialID: v.ID, RegistryID: harbor}
	if _, err := e.store.Link(e.admin, link); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || got.RegistryID == nil || *got.RegistryID != harbor {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	if _, err := e.store.Link(e.admin, link); err == nil {
		t.Error("a credential that serves a server is a conflict")
	}
	lists, err := e.store.ListByRegistry(e.admin, credential.RegistryListInput{Registries: []entity.ContainerRegistryID{harbor}})
	if err != nil || len(lists.Successes) != 1 || len(lists.Successes[0].Page.Items) != 1 || lists.Successes[0].Page.Items[0].ID != v.ID {
		t.Fatalf("ListByRegistry() = %+v, %v", lists, err)
	}
	if _, err := e.store.Unlink(e.admin, link); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Unlink(e.admin, link); err == nil {
		t.Error("a pair that is not related is not found")
	}
	if _, err := e.store.Link(e.user, link); err == nil {
		t.Error("a user with no permission cannot link")
	}
}

func TestScopedSearchOfTheOwner(t *testing.T) {
	e := newEnv(t)
	var domainID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "cred-"+suffix()).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	domain := entity.NewID[entity.DomainKind](domainID)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionGlobal(t.Context(), tx, domain.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	scope := credential.DomainScope(domain)
	in := basicInput("owned")
	in.Scope = &scope
	owned, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, basicInput("global")); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.ScopedSearch(e.admin, []credential.Scope{scope}, credential.SearchInput{})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != owned.ID {
		t.Fatalf("ScopedSearch() = %+v, %v", res, err)
	}
	if _, err := e.store.ScopedSearch(e.user, []credential.Scope{scope}, credential.SearchInput{}); err == nil {
		t.Error("a user with no permission in the scope cannot search it")
	}
}

// scopeGrants is a PermissionReader that gives the bits in governed on a scope and nothing else:
// the bits a user holds in its own scope through the role made from user_owner.
type scopeGrants struct {
	governed map[entity.RuntimeID]rbac.Permission
}

func (scopeGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return make(map[entity.RuntimeID]rbac.Permission, len(ids)), nil
}

func (g scopeGrants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, s := range q.Scopes {
		out[s] = g.governed[s]
	}
	return out, nil
}

// An ordinary user with the CREATE bit on credentials in its own user scope makes a credential
// of that scope, and one with no bit is refused.
func TestAUserMakesACredentialOfItsOwnScopeWithTheCreateBit(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	var domain, userID uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "own-"+suffix()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('p', 0, 0, 0, 0) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p', false, rp.id, sp.id FROM rp, sp RETURNING id`, "u-"+suffix(), domain).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](userID)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionGlobal(t.Context(), tx, user.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	build := func(bits rbac.Permission) *credentialstore.Store {
		store, err := credentialstore.New(credentialstore.Deps{
			Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(scopeGrants{governed: map[entity.RuntimeID]rbac.Permission{user.Runtime(): bits}}, singletons), Audit: dropAudit{}, Positions: writepos.New()},
			Graph:    graph.New(),
			History:  history.New(),
			Secrets:  secrets,
			Wakeup:   dropWake{},
		})
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: rbac.User}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	scope := credential.UserScope(user)
	in := basicInput("mine")
	in.Scope = &scope
	if _, err := build(0).Create(ctx, in); err == nil {
		t.Fatal("a user with no bit in its scope cannot make a credential")
	} else if k, _ := errcode.KindOf(err); k != errcode.Forbidden {
		t.Fatalf("Create() kind = %v, want Forbidden", k)
	}
	got, err := build(rbac.PermissionCreate).Create(ctx, in)
	if err != nil || got.Name != "mine" {
		t.Fatalf("Create() = %+v, %v, want the credential of the user scope", got, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := credentialstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
