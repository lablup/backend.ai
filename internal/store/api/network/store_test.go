package networkstore_test

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	networkstore "github.com/lablup/backend.ai/internal/store/api/network"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

const driverName = "bridge"

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// wake counts the wake-ups of the network reconciler.
type wake struct {
	networks atomic.Int32
}

func (w *wake) Notify(t entity.Type) {
	if t == network.Type() {
		w.networks.Add(1)
	}
}

type env struct {
	pool    *pgxpool.Pool
	store   *networkstore.Store
	wake    *wake
	admin   context.Context
	user    entity.UserID
	project entity.ProjectID
	domain  entity.DomainID
}

func newStore(t *testing.T, pool *pgxpool.Pool, w *wake) *networkstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := networkstore.New(networkstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   w,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	w := &wake{}
	e := &env{pool: pool, store: newStore(t, pool, w), wake: w}
	f := insertFixture(t, pool)
	e.domain, e.user, e.project = f.domain, f.user, f.project
	e.admin = ctxOf(requestctx.ActorUser{ID: e.user, Role: rbac.Superadmin})
	return e
}

func ctxOf(u requestctx.ActorUser) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// fixture is the rows a test needs: a domain with a user and a project.
type fixture struct {
	domain  entity.DomainID
	user    entity.UserID
	project entity.ProjectID
}

func insertFixture(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	ctx := t.Context()
	name := "net-" + uuid.Must(uuid.NewV7()).String()[:8]
	var domainID, userID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	f := fixture{domain: entity.NewID[entity.DomainKind](domainID), user: entity.NewID[entity.UserKind](userID)}
	f.project = insertProject(t, pool, f.domain, name)
	insertGroup(t, pool, f.project, groupRow{name: "g-" + name, driver: driverName, isDefault: true})
	provision(t, pool, f.domain.Runtime(), f.user.Runtime())
	provisionIn(t, pool, f.project.Runtime(), f.domain.Runtime())
	return f
}

// insertProject adds a ready project of the domain. The rows of the old policy table stay for
// the columns that still need them.
func insertProject(t *testing.T, pool *pgxpool.Pool, domain entity.DomainID, name string) entity.ProjectID {
	t.Helper()
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, "pp-"+name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domain.UUID(), name, "pp-"+name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id)
}

// groupRow is the values of a resource group a test inserts.
type groupRow struct {
	name, driver string
	isDefault    bool
}

// insertGroup adds an active resource group of the project with the default network driver
// (empty is none).
func insertGroup(t *testing.T, pool *pgxpool.Pool, project entity.ProjectID, g groupRow) entity.ResourceGroupID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, network_driver, scheduling_profile_id)
		VALUES ($1, $2, NULLIF($3, ''), (SELECT id FROM scheduling_profiles LIMIT 1)) RETURNING id`, g.name, g.isDefault, g.driver).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_resource_group_relations (project_id, resource_group_id) VALUES ($1, $2)`, project.UUID(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO domain_resource_group_relations (domain_id, resource_group_id) SELECT domain_id, $2 FROM projects WHERE id = $1`, project.UUID(), id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ResourceGroupKind](id)
}

// provision gives each entity its graph node, which the scopes of a create need.
func provision(t *testing.T, pool *pgxpool.Pool, ids ...entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, id := range ids {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// provisionIn gives the project its graph node under the domain.
func provisionIn(t *testing.T, pool *pgxpool.Pool, project, domain entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{domain}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// ownerCtx is the user of the fixture as a user with no system role.
func (e *env) ownerCtx() context.Context {
	return ctxOf(requestctx.ActorUser{ID: e.user, Role: rbac.User})
}

// grantIn gives the user a role of the project scope that holds the bits on the networks.
func (e *env) grantIn(t *testing.T, project entity.ProjectID, bits ...rbac.Permission) {
	t.Helper()
	e.grant(t, "project", project.UUID(), bits...)
}

// grant gives the user a role of the scope that holds the bits on the networks.
func (e *env) grant(t *testing.T, scopeType string, scope uuid.UUID, bits ...rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('grant-'||gen_random_uuid()::text, 'custom', 'ready', $2, $1) RETURNING id`, scope, scopeType).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, b := range bits {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'network', $2, true)`, role, int16(b)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, e.user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

func (e *env) setState(t *testing.T, n network.Network, state network.State) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `UPDATE networks SET state = $2, state_changed_at = now() WHERE id = $1`, n.ID.UUID(), string(state)); err != nil {
		t.Fatal(err)
	}
}

func (e *env) create(t *testing.T, name string) network.Network {
	t.Helper()
	n, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateMakesACreatingNetworkAndWakesTheWorker(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "shared")
	if n.State != network.StateCreating || n.DesiredState != network.NoRequest || n.Driver != driverName || n.DomainID != e.domain {
		t.Fatalf("created = %+v; want creating with the default driver and the domain of the project", n)
	}
	if got := e.wake.networks.Load(); got != 1 {
		t.Errorf("wake-ups = %d, want 1", got)
	}
	got, err := e.store.Get(e.admin, n.ID)
	if err != nil || got.ID != n.ID || got.State != network.StateCreating || got.ProjectID != e.project {
		t.Fatalf("get = %+v, %v; want the creating network", got, err)
	}
	var objects int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE external_kind = 'network' AND external_id = $1`, n.ID.UUID().String()).Scan(&objects); err != nil || objects != 1 {
		t.Errorf("runtime objects = %d, %v; want 1", objects, err)
	}
}

func TestTheAllowedScopeIsIsolatedByDefaultAndChangesByUpdate(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "shared")
	if n.AllowedScope != network.AllowedIsolated {
		t.Fatalf("a network created with no scope = %q, want isolated", n.AllowedScope)
	}
	project := network.AllowedProject
	made, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "wide", AllowedScope: &project})
	if err != nil || made.AllowedScope != network.AllowedProject {
		t.Fatalf("create with the scope project = %+v, %v", made, err)
	}
	isolated := network.AllowedIsolated
	got, err := e.store.Update(e.admin, made.ID, network.UpdateInput{AllowedScope: &isolated})
	if err != nil || got.AllowedScope != network.AllowedIsolated || got.Name != "wide" {
		t.Fatalf("update of the scope only = %+v, %v, want the scope changed and the name kept", got, err)
	}
	read, err := e.store.Get(e.admin, made.ID)
	if err != nil || read.AllowedScope != network.AllowedIsolated {
		t.Fatalf("get = %+v, %v, want the changed scope", read, err)
	}
	found, err := e.store.GlobalSearch(e.admin, network.SearchInput{Filter: network.Filter{State: &query.EnumFilter[network.State]{Equals: ptr(network.StateCreating)}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range found.Items {
		if it.AllowedScope == "" {
			t.Errorf("a searched network has no scope: %+v", it)
		}
	}
	if _, err := e.store.Purge(e.admin, made.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, made.ID, network.UpdateInput{AllowedScope: &project}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("update of the scope after the purge request = %v, want conflict", err)
	}
}

func TestAnUnknownAllowedScopeIsInvalidAndTheColumnRefusesIt(t *testing.T) {
	e := newEnv(t)
	bad := network.AllowedScope("everyone")
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n", AllowedScope: &bad}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("create = %v, want invalid input", err)
	}
	n := e.create(t, "shared")
	if _, err := e.store.Update(e.admin, n.ID, network.UpdateInput{AllowedScope: &bad}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("update = %v, want invalid input", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE networks SET allowed_scope = 'everyone' WHERE id = $1`, n.ID.UUID()); err == nil {
		t.Error("the column accepted a scope outside isolated and project")
	}
}

func TestCreateWithoutADriverIsInvalid(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET network_driver = NULL`); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n"})
	if !errors.Is(err, errcode.InvalidInput) || e.wake.networks.Load() != 0 {
		t.Errorf("create without a driver = %v, wake-ups %d; want invalid input and no wake-up", err, e.wake.networks.Load())
	}
}

func TestCreateWithoutAResourceGroupTakesTheFirstActiveOne(t *testing.T) {
	e := newEnv(t)
	insertGroup(t, e.pool, e.project, groupRow{name: "a-first-by-name", driver: "other"})
	if n := e.create(t, "n"); n.Driver != driverName {
		t.Errorf("driver = %q, want the default group's %q", n.Driver, driverName)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET is_active = false WHERE is_default`); err != nil {
		t.Fatal(err)
	}
	if n := e.create(t, "m"); n.Driver != "other" {
		t.Errorf("driver = %q, want the next active group's other", n.Driver)
	}
}

func TestCreateSkipsAGroupTheDomainDoesNotUse(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM domain_resource_group_relations`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n"}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a group the domain no longer uses = %v, want invalid input", err)
	}
}

func TestCreateTakesAGroupWithADriverWhenTheDefaultHasNone(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET network_driver = NULL WHERE is_default`); err != nil {
		t.Fatal(err)
	}
	insertGroup(t, e.pool, e.project, groupRow{name: "z-other", driver: "other"})
	if n := e.create(t, "n"); n.Driver != "other" {
		t.Errorf("driver = %q, want the driver of the other group", n.Driver)
	}
}

func TestCreateWithAResourceGroupTakesItsDriver(t *testing.T) {
	e := newEnv(t)
	g := insertGroup(t, e.pool, e.project, groupRow{name: "named", driver: "other"})
	n, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n", ResourceGroupID: &g})
	if err != nil || n.Driver != "other" {
		t.Fatalf("create = %+v, %v; want the driver of the named group", n, err)
	}
	var unrelated uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, network_driver, scheduling_profile_id)
		VALUES ('unrelated', 'x', (SELECT id FROM scheduling_profiles LIMIT 1)) RETURNING id`).Scan(&unrelated); err != nil {
		t.Fatal(err)
	}
	other := entity.NewID[entity.ResourceGroupKind](unrelated)
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n2", ResourceGroupID: &other}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a group the project does not use = %v, want invalid input", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE resource_groups SET is_active = false WHERE id = $1`, g.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n3", ResourceGroupID: &g}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an inactive group = %v, want invalid input", err)
	}
}

func TestCreateRejectsABadName(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"", string(make([]rune, network.MaxNameLength+1))} {
		if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: name}); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("create named %d characters = %v, want invalid input", len([]rune(name)), err)
		}
	}
}

func TestCreateInAProjectThatIsNotReadyConflicts(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.project.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "n"}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("create in a deleted project = %v, want conflict", err)
	}
}

func TestCreateOverTheLimitOfTheResourcePolicyConflicts(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified, max_network_count) VALUES (gen_random_uuid()::text, 'UNLIMITED', 1) RETURNING id)
		UPDATE projects SET resource_policy_id = rp.id FROM rp WHERE projects.id = $1`, e.project.UUID()); err != nil {
		t.Fatal(err)
	}
	e.create(t, "first")
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "second"}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("second create over a limit of 1 = %v, want conflict", err)
	}
	if got := e.wake.networks.Load(); got != 1 {
		t.Errorf("wake-ups = %d, want 1: a refused create does not wake the worker", got)
	}
}

func TestScopedSearchKeepsTheProjectScope(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "mine")
	e.setState(t, n, network.StateReady)
	other := insertProject(t, e.pool, e.domain, "other-"+uuid.Must(uuid.NewV7()).String()[:8])
	provisionIn(t, e.pool, other.Runtime(), e.domain.Runtime())
	e.grantIn(t, e.project, rbac.PermissionRead)
	owner := e.ownerCtx()

	res, err := e.store.ScopedSearch(owner, []network.Scope{network.ProjectScope(e.project)}, network.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != n.ID || res.Items[0].DomainID != e.domain {
		t.Fatalf("scoped search of the granted project = %+v, %v; want the network with its domain", res.Items, err)
	}
	if _, err := e.store.ScopedSearch(owner, []network.Scope{network.ProjectScope(other)}, network.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("scoped search of a project the user cannot read = %v, want forbidden", err)
	}
	if _, err := e.store.ScopedSearch(owner, []network.Scope{network.ProjectScope(e.project), network.ProjectScope(other)}, network.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("scoped search with one refused scope = %v, want forbidden", err)
	}
}

func TestScopedSearchReadsADomainAsItsProjects(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	e.setState(t, n, network.StateReady)
	for _, sc := range []network.Scope{network.DomainScope(e.domain), network.ProjectScope(e.project)} {
		res, err := e.store.ScopedSearch(e.admin, []network.Scope{sc}, network.SearchInput{})
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != n.ID {
			t.Errorf("scope %v: %+v, %v; want the network", sc.Kind, res.Items, err)
		}
	}
}

func TestAUserWithTheRoleOfTheDomainReadsItsNetworks(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	e.setState(t, n, network.StateReady)
	e.grant(t, "domain", e.domain.UUID(), rbac.PermissionRead)
	res, err := e.store.ScopedSearch(e.ownerCtx(), []network.Scope{network.DomainScope(e.domain)}, network.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != n.ID {
		t.Fatalf("scoped search of the domain by a domain role = %+v, %v; want the network", res.Items, err)
	}
}

func TestScopedSearchWithoutAScopeIsInvalid(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.ScopedSearch(e.admin, nil, network.SearchInput{}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("scoped search with no scope = %v, want invalid input", err)
	}
}

func TestSearchReturnsReadyNetworksUnlessAStateIsNamed(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	scopes := []network.Scope{network.ProjectScope(e.project)}
	res, err := e.store.ScopedSearch(e.admin, scopes, network.SearchInput{})
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("search of a creating network with no state = %+v, %v; want none", res.Items, err)
	}
	creating := network.StateCreating
	named := network.SearchInput{Filter: network.Filter{State: &query.EnumFilter[network.State]{Equals: &creating}}}
	res, err = e.store.ScopedSearch(e.admin, scopes, named)
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != n.ID {
		t.Fatalf("search for creating = %+v, %v; want the network", res.Items, err)
	}
	nested := network.SearchInput{Filter: network.Filter{Or: []network.Filter{named.Filter}}}
	if res, err = e.store.GlobalSearch(e.admin, nested); err != nil || len(res.Items) != 1 {
		t.Fatalf("global search with the state nested = %+v, %v; want the network", res.Items, err)
	}
	e.setState(t, n, network.StateReady)
	res, err = e.store.GlobalSearch(e.admin, network.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].DomainID != e.domain {
		t.Fatalf("global search of a ready network = %+v, %v; want the network with its domain", res.Items, err)
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "alpha"), e.create(t, "beta")
	e.setState(t, a, network.StateReady)
	e.setState(t, b, network.StateReady)
	name := "alp"
	res, err := e.store.GlobalSearch(e.admin, network.SearchInput{Filter: network.Filter{Name: &query.StringFilter{StartsWith: &name}}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != a.ID {
		t.Errorf("name starts with alp = %+v, %v; want alpha", res.Items, err)
	}
	driver := driverName
	res, err = e.store.GlobalSearch(e.admin, network.SearchInput{Filter: network.Filter{Driver: &query.StringFilter{Equals: &driver}}})
	if err != nil || len(res.Items) != 2 {
		t.Errorf("driver = bridge = %+v, %v; want both", res.Items, err)
	}
}

func TestUpdateChangesTheNameUnlessPurgeIsRequested(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "old")
	renamed := "new"
	got, err := e.store.Update(e.admin, n.ID, network.UpdateInput{Name: &renamed})
	if err != nil || got.Name != "new" || got.State != network.StateCreating {
		t.Fatalf("update = %+v, %v; want the name changed", got, err)
	}
	if _, err := e.store.Purge(e.admin, n.ID); err != nil {
		t.Fatal(err)
	}
	again := "again"
	if _, err := e.store.Update(e.admin, n.ID, network.UpdateInput{Name: &again}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("update after the purge request = %v, want conflict", err)
	}
}

func TestPurgeRequestsTheDeletionAndKeepsTheRow(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	before := e.wake.networks.Load()
	got, err := e.store.Purge(e.admin, n.ID)
	if err != nil || got.DesiredState != network.DesiredPurged || got.State != network.StateCreating {
		t.Fatalf("purge = %+v, %v; want desired purged and the state as it was", got, err)
	}
	if e.wake.networks.Load() != before+1 {
		t.Errorf("the purge request did not wake the worker")
	}
	if _, err := e.store.Get(e.admin, n.ID); err != nil {
		t.Errorf("get after the purge request = %v; the row stays until the worker deletes it", err)
	}
	if again, err := e.store.Purge(e.admin, n.ID); err != nil || again.DesiredState != network.DesiredPurged {
		t.Errorf("repeated purge = %+v, %v; want the same network", again, err)
	}
	if e.wake.networks.Load() != before+1 {
		t.Errorf("a repeated purge request woke the worker again")
	}
}

func TestPartialBulkPurgeAnswersEachItem(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	missing := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	res, err := e.store.PartialBulkPurge(e.admin, []entity.NetworkID{n.ID, missing})
	if err != nil || len(res.Successes) != 1 || res.Successes[0].DesiredState != network.DesiredPurged || len(res.Failed) != 1 || res.Failed[0].ID != missing {
		t.Fatalf("partial bulk purge = %+v, %v; want one purged and the missing one failed", res, err)
	}
}

func TestOwnerWithoutThePurgeBitCannotPurge(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "n")
	e.grantIn(t, e.project, rbac.PermissionRead, rbac.PermissionUpdate)
	if _, err := e.store.Purge(e.ownerCtx(), n.ID); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("purge without the purge bit = %v, want forbidden", err)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	e.create(t, "n")
	spec, orders := networkstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// own makes the network the one of a session. The foreign key is dropped in the database of the
// test, so the test needs no session row.
func (e *env) own(t *testing.T, id entity.NetworkID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE networks DROP CONSTRAINT fk_networks_owner_session_id_sessions`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE networks SET owner_session_id = gen_random_uuid() WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
}

// A network a session owns is not counted against max_network_count: a project at its limit
// still creates one.
func TestTheNetworkOfASessionDoesNotCountAgainstTheLimit(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified, max_network_count) VALUES (gen_random_uuid()::text, 'UNLIMITED', 1) RETURNING id)
		UPDATE projects SET resource_policy_id = rp.id FROM rp WHERE projects.id = $1`, e.project.UUID()); err != nil {
		t.Fatal(err)
	}
	owned := e.create(t, "owned")
	e.own(t, owned.ID)
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "own"}); err != nil {
		t.Fatalf("create at the limit of 1 with only a network of a session = %v, want success", err)
	}
	if _, err := e.store.Create(e.admin, network.CreateInput{ProjectID: e.project, Name: "over"}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("create over the limit = %v, want conflict", err)
	}
}

// The network of a session is neither renamed nor purged through the API.
func TestTheNetworkOfASessionIsNeitherRenamedNorPurged(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "owned")
	e.own(t, n.ID)
	renamed := "other"
	if _, err := e.store.Update(e.admin, n.ID, network.UpdateInput{Name: &renamed}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("update of the network of a session = %v, want conflict", err)
	}
	if _, err := e.store.Purge(e.admin, n.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge of the network of a session = %v, want conflict", err)
	}
	got, err := e.store.Get(e.admin, n.ID)
	if err != nil || got.Name != "owned" || got.DesiredState != network.NoRequest {
		t.Errorf("network = %+v, %v, want it unchanged", got, err)
	}
}

// A purge that is requested already is answered as it is, also for the network of a session.
func TestPurgeOfAnOwnedNetworkWhoseRequestIsDoneIsUnchanged(t *testing.T) {
	e := newEnv(t)
	n := e.create(t, "owned")
	if _, err := e.pool.Exec(t.Context(), `UPDATE networks SET desired_state = 'purged' WHERE id = $1`, n.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	e.own(t, n.ID)
	got, err := e.store.Purge(e.admin, n.ID)
	if err != nil || got.DesiredState != network.DesiredPurged {
		t.Errorf("purge = %+v, %v, want the network as it is", got, err)
	}
}

func ptr[T any](v T) *T { return &v }
