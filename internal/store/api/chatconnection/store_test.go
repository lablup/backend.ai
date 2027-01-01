package chatconnectionstore_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	chatconnectionstore "github.com/lablup/backend.ai/internal/store/api/chatconnection"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// recorder keeps the audit entries of the operations.
type recorder struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (r *recorder) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
	return nil
}

// text is what the entries say.
func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.entries {
		fmt.Fprintf(&b, "%s %d %s %v\n", e.Operation.ActionName, e.Result, e.Description, e.Err)
	}
	return b.String()
}

func configPool(t *testing.T) *secret.Pool {
	t.Helper()
	c := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{
			ActiveKeyID: "v1",
			Keys:        map[string]string{"v1": base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize))},
		},
	}
	p, err := c.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type env struct {
	pool    *pgxpool.Pool
	store   *chatconnectionstore.Store
	audit   *recorder
	secrets *secret.Pool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, audit: &recorder{}, secrets: configPool(t)}
	e.store, err = chatconnectionstore.New(chatconnectionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: e.audit, Positions: writepos.New()},
		Secrets:  e.secrets,
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// owner inserts a user who may read and update itself.
func owner(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	u := insertUser(t, pool, name)
	addNode(t, pool, u)
	grantSelf(t, pool, u, rbac.PermissionRead)
	grantSelf(t, pool, u, rbac.PermissionUpdate)
	return u
}

const plainKey = "HIDDEN-KEY-value"

func create(name string) chatconnection.CreateInput {
	k := chatconnection.APIKey(plainKey)
	return chatconnection.CreateInput{Name: name, BaseURL: "https://llm.example.com/v1/", APIKey: &k}
}

func wantKind(t *testing.T, step string, err error, want errcode.Kind) {
	t.Helper()
	if kind, _ := errcode.KindOf(err); kind != want {
		t.Errorf("%s = %v, want %s", step, err, want)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	return actingCtx(u, u)
}

func actingCtx(requester, actedAs requestctx.ActorUser) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-chat")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(requester, actedAs))
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// addNode adds the permission graph node of the user, which owns and governs itself.
func addNode(t *testing.T, pool *pgxpool.Pool, user entity.UserID) {
	t.Helper()
	var node uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`,
		string(entity.UserKind{}.Type()), user.UUID()).Scan(&node)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	exec(t, pool, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
}

// grantSelf gives the user a role of its own scope that holds the permission on the user type.
func grantSelf(t *testing.T, pool *pgxpool.Pool, user entity.UserID, p rbac.Permission) {
	t.Helper()
	grant(t, pool, roleGrant{holder: user, scope: user, permission: p})
}

// roleGrant is a role of the scope of a user that holds a permission on the user type.
type roleGrant struct {
	holder, scope entity.UserID
	permission    rbac.Permission
}

func grant(t *testing.T, pool *pgxpool.Pool, g roleGrant) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(g.scope.Runtime().Type), g.scope.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.UserKind{}.Type()), int16(g.permission))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, g.holder.UUID(), role)
}

func TestTheOwnerCreatesGetsAndSearches(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-own")
	ctx := actorCtx(u, rbac.User)
	model := "m"
	in := create("one")
	in.Model = &model
	created, err := e.store.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if !created.HasAPIKey || created.BaseURL != "https://llm.example.com/v1" || created.Model == nil || *created.Model != model || created.UserID != u {
		t.Fatalf("Create = %+v", created)
	}
	without := create("two")
	without.APIKey = nil
	if _, err := e.store.Create(ctx, without); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(ctx, created.ID)
	if err != nil || got.ID != created.ID || !got.HasAPIKey {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	res, err := e.store.MySearch(ctx, chatconnection.SearchInput{Order: []query.Order[chatconnection.OrderField]{{Field: chatconnection.OrderName, Direction: query.Asc}}})
	if err != nil || res.Total != 2 || len(res.Items) != 2 || !res.Items[0].HasAPIKey || res.Items[1].HasAPIKey {
		t.Fatalf("MySearch = %+v, %v", res, err)
	}
	name := "two"
	res, err = e.store.MySearch(ctx, chatconnection.SearchInput{Filter: chatconnection.Filter{
		Not: []chatconnection.Filter{{FieldID: &query.UUIDFilter{In: []uuid.UUID{created.ID.UUID()}}}},
		And: []chatconnection.Filter{{Name: &query.StringFilter{Equals: &name}}},
	}})
	if err != nil || res.Total != 1 || res.Items[0].Name != "two" {
		t.Fatalf("filtered MySearch = %+v, %v", res, err)
	}
}

// Another user, a superadmin and a monitor do not reach the connection, and an id of another
// user is answered as an id of no row.
func TestNoOtherUserReachesAConnection(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-gate-owner")
	other := owner(t, e.pool, "chat-gate-other")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	// A superadmin gets the miss as it is, and any other role the answer of a key that cannot be
	// resolved. Each answers the id of another user as an id of no row.
	for _, c := range []struct {
		role rbac.SystemRole
		want errcode.Kind
	}{{rbac.User, errcode.InvalidInput}, {rbac.Superadmin, errcode.NotFound}, {rbac.Monitor, errcode.InvalidInput}} {
		ctx := actorCtx(other, c.role)
		_, ofOther := e.store.Get(ctx, created.ID)
		_, ofNone := e.store.Get(ctx, missing)
		wantKind(t, fmt.Sprintf("%v: Get of another user", c.role), ofOther, c.want)
		wantKind(t, fmt.Sprintf("%v: Get of no row", c.role), ofNone, c.want)
		res, err := e.store.MySearch(ctx, chatconnection.SearchInput{})
		if err != nil || res.Total != 0 || len(res.Items) != 0 {
			t.Errorf("%v: MySearch = %+v, %v; want no connection of another user", c.role, res, err)
		}
	}
}

// BulkGet passes the ids that Get passes and fails the ids that Get fails, for each role.
func TestBulkGetDecidesEachIDAsGetDoes(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-bulk-owner")
	other := owner(t, e.pool, "chat-bulk-other")
	var own []chatconnection.ID
	for _, name := range []string{"one", "two"} {
		c, err := e.store.Create(actorCtx(u, rbac.User), create(name))
		if err != nil {
			t.Fatal(err)
		}
		own = append(own, c.ID)
	}
	theirs, err := e.store.Create(actorCtx(other, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	ids := []chatconnection.ID{own[1], theirs.ID, missing, own[0]}

	for _, c := range []struct {
		role   rbac.SystemRole
		failed errcode.Kind
	}{{rbac.User, errcode.Forbidden}, {rbac.Superadmin, errcode.NotFound}, {rbac.Monitor, errcode.NotFound}} {
		ctx := actorCtx(u, c.role)
		res, err := e.store.BulkGet(ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		var passed, failed []chatconnection.ID
		for _, id := range ids {
			if _, err := e.store.Get(ctx, id); err != nil {
				failed = append(failed, id)
			} else {
				passed = append(passed, id)
			}
		}
		var got, gotFailed []chatconnection.ID
		for _, s := range res.Successes {
			got = append(got, s.ID)
			if !s.HasAPIKey || s.UserID != u {
				t.Errorf("%v: BulkGet item = %+v, want a connection of the user with a key", c.role, s)
			}
		}
		for _, f := range res.Failed {
			gotFailed = append(gotFailed, f.ID)
			wantKind(t, fmt.Sprintf("%v: BulkGet of an id it fails", c.role), f.Err, c.failed)
		}
		if !slices.Equal(got, passed) || !slices.Equal(gotFailed, failed) || !slices.Equal(got, []chatconnection.ID{own[1], own[0]}) {
			t.Errorf("%v: BulkGet = %v failed %v, Get passes %v fails %v", c.role, got, gotFailed, passed, failed)
		}
	}

	admin := insertUser(t, e.pool, "chat-bulk-admin")
	_, err = e.store.BulkGet(actingCtx(requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}, requestctx.ActorUser{ID: u, Role: rbac.User}), ids)
	wantKind(t, "BulkGet as another user", err, errcode.Forbidden)
}

func TestARequestThatActsAsAnotherUserIsRefused(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-actas-owner")
	admin := insertUser(t, e.pool, "chat-actas-admin")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := actingCtx(requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}, requestctx.ActorUser{ID: u, Role: rbac.User})
	_, err = e.store.Create(ctx, create("two"))
	wantKind(t, "Create", err, errcode.Forbidden)
	_, err = e.store.Get(ctx, created.ID)
	wantKind(t, "Get", err, errcode.Forbidden)
	_, err = e.store.MySearch(ctx, chatconnection.SearchInput{})
	wantKind(t, "MySearch", err, errcode.Forbidden)
	last := e.audit.entries[len(e.audit.entries)-1]
	if len(e.audit.entries) != 2 || last.Result != audit.Refused {
		t.Errorf("audit = %s, want the refusal of the create", e.audit.text())
	}
}

func TestAUsedNameIsAConflictAlsoAtOnce(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-name")
	other := owner(t, e.pool, "chat-name-other")
	ctx := actorCtx(u, rbac.User)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.store.Create(ctx, create("same"))
		}()
	}
	wg.Wait()
	made := 0
	for _, err := range errs {
		if err == nil {
			made++
			continue
		}
		wantKind(t, "Create", err, errcode.Conflict)
	}
	if made != 1 {
		t.Errorf("created %d connections of one name, want 1", made)
	}
	if _, err := e.store.Create(actorCtx(other, rbac.User), create("same")); err != nil {
		t.Errorf("Create of another user with the name: %v", err)
	}
}

func TestTheDatabaseHoldsTheCiphertextOfTheRowOnly(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-secret")
	ctx := actorCtx(u, rbac.User)
	created, err := e.store.Create(ctx, create("one"))
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT api_key FROM chat_connections WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "bai-enc:1:config:v1:") || strings.Contains(stored, plainKey) {
		t.Fatalf("stored = %q", stored)
	}
	col, err := secretcol.NewRowBound(e.secrets, schema.ChatConnectionsAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := col.DecryptFor(t.Context(), created.ID.UUID(), stored); err != nil || got != plainKey {
		t.Fatalf("DecryptFor = %v", err)
	}
	if _, err := col.DecryptFor(t.Context(), uuid.Must(uuid.NewV7()), stored); err == nil {
		t.Fatal("a value copied to another row decrypts")
	}
	_, err = e.store.Create(ctx, create("one"))
	wantKind(t, "Create", err, errcode.Conflict)
	if log := e.audit.text(); strings.Contains(log, plainKey) || strings.Contains(log, "bai-enc:") {
		t.Errorf("the audit entries hold the key: %s", log)
	}
	if strings.Contains(fmt.Sprint(err), plainKey) {
		t.Errorf("the error holds the key: %v", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := chatconnectionstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
