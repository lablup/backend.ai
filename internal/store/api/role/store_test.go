package rolestore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	rolestore "github.com/lablup/backend.ai/internal/store/api/role"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

type env struct {
	pool   *pgxpool.Pool
	roles  *rolestore.Store
	gate   *rbacstore.Gate
	global entity.RuntimeID
	admin  context.Context
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func adminCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	for _, q := range []string{
		`UPDATE resource_policies SET is_user_default = false, is_project_default = false`,
		`UPDATE storage_policies SET is_user_default = false, is_project_default = false`,
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED'), ('project-default', false, true, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false), ('project-default', false, true)`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	provisionPolicies(t, pool, singletons.Global)
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	pools := db.NewPools(pool, nil, nil, "")
	roles, err := rolestore.New(rolestore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, roles: roles, gate: gate, global: singletons.Global, admin: adminCtx()}
}

func provisionPolicies(t *testing.T, pool *pgxpool.Pool, global entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, kind := range []struct {
		table string
		of    func(uuid.UUID) entity.RuntimeID
	}{
		{"resource_policies", func(id uuid.UUID) entity.RuntimeID { return entity.NewID[entity.ResourcePolicyKind](id).Runtime() }},
		{"storage_policies", func(id uuid.UUID) entity.RuntimeID { return entity.NewID[entity.StoragePolicyKind](id).Runtime() }},
	} {
		ids := policyIDs(t, tx, `SELECT id FROM `+kind.table)
		for _, id := range ids {
			if err := graph.New().ProvisionIn(t.Context(), tx, kind.of(id), []entity.RuntimeID{global}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func policyIDs(t *testing.T, tx pgx.Tx, query string) []uuid.UUID {
	t.Helper()
	rows, err := tx.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e env) domain(t *testing.T) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, d.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return d
}

func (e env) user(t *testing.T, d entity.DomainID) entity.UserID {
	t.Helper()
	name := "u" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready'
		FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp RETURNING id`, name, d.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	u := entity.NewID[entity.UserKind](id)
	e.provision(t, u.Runtime(), d.Runtime())
	return u
}

func (e env) project(t *testing.T, d entity.DomainID) entity.ProjectID {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'general-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, d.UUID(), suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	p := entity.NewID[entity.ProjectKind](id)
	e.provision(t, p.Runtime(), d.Runtime())
	return p
}

// provision gives an entity its node in the permission graph, created in the scope.
func (e env) provision(t *testing.T, id, scope entity.RuntimeID) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{scope}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// join makes the user a member of the project.
func (e env) join(t *testing.T, p entity.ProjectID, u entity.UserID) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().AddMembership(t.Context(), tx, []entity.RuntimeID{p.Runtime()}, []entity.RuntimeID{u.Runtime()}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (e env) projectRole(t *testing.T, d entity.DomainID) (entity.ProjectID, role.Role) {
	t.Helper()
	p := e.project(t, d)
	r, err := e.roles.Create(e.admin, role.CreateInput{Name: "r" + suffix(), Scope: role.OwnerScope{ID: p.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	return p, r
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestLinkToAUserOutsideTheProjectOfAProjectRoleIsAConflict(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	u := e.user(t, d)
	_, r := e.projectRole(t, d)
	_, err := e.roles.Users().Link(e.admin, role.UserPair{RoleID: r.ID, UserID: u})
	if !errors.Is(err, errcode.Conflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if n := e.count(t, `SELECT count(*) FROM role_user_relations WHERE role_id = $1`, r.ID.UUID()); n != 0 {
		t.Fatalf("%d relations after a refused link", n)
	}
}

// A resource group linked to both the project and the user does not make the user a member.
func TestLinkToAUserThatOnlySharesAResourceGroupWithTheProjectIsRefused(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	u := e.user(t, d)
	p, r := e.projectRole(t, d)
	group := entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		g := graph.New()
		if err := g.ProvisionGlobal(t.Context(), tx, group); err != nil {
			return err
		}
		for _, scope := range []entity.RuntimeID{p.Runtime(), u.Runtime()} {
			if err := g.Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: group}, rbac.PermissionRead); err != nil {
				return err
			}
			if err := g.WidenShare(t.Context(), tx, graph.Link{Scope: group, Entity: scope}, rbac.PermissionRead); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err := e.roles.Users().Link(e.admin, role.UserPair{RoleID: r.ID, UserID: u})
	if !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "does not belong to project "+p.UUID().String()) {
		t.Fatalf("err = %v, want not a project member", err)
	}
	if n := e.count(t, `SELECT count(*) FROM role_user_relations WHERE role_id = $1`, r.ID.UUID()); n != 0 {
		t.Fatalf("%d relations after a refused link", n)
	}
}

func TestUnlinkOfTheLastRoleKeepsTheProjectMembership(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	u := e.user(t, d)
	p, r := e.projectRole(t, d)
	e.join(t, p, u)
	pair := role.UserPair{RoleID: r.ID, UserID: u}
	if _, err := e.roles.Users().Link(e.admin, pair); err != nil {
		t.Fatalf("link: %v", err)
	}
	if _, err := e.roles.Users().Unlink(e.admin, pair); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM role_user_relations WHERE role_id = $1 AND user_id = $2`, r.ID.UUID(), u.UUID()); n != 0 {
		t.Fatalf("%d relations after the unlink", n)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	reached, err := graph.New().Reached(t.Context(), tx, p.Runtime(), []entity.RuntimeID{u.Runtime()})
	if err != nil || len(reached) != 1 {
		t.Fatalf("the project still reaches the user = %v, %v", reached, err)
	}
	if _, err := e.roles.Users().Link(e.admin, pair); err != nil {
		t.Fatalf("link again: %v", err)
	}
}

func userCtx(u entity.UserID) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	a := requestctx.ActorUser{ID: u, Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(a, a))
}

// readProjects is the READ of the projects in a scope, decided by the gate.
func (e env) readProjects(u entity.UserID, scope entity.RuntimeID) error {
	tx, err := e.pool.Begin(context.Background())
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	op := rbac.ScopeOp{Operation: rbac.Operation{EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "test_read_projects", CodeOperation: errcode.Read}}
	return e.gate.Scope(userCtx(u), tx, op, []entity.RuntimeID{scope})
}

func TestAUserHoldingADeletedRoleGetsNoPermissionOfIt(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	u := e.user(t, d)
	r, err := e.roles.Create(e.admin, role.CreateInput{Name: "reader-" + suffix(), Scope: role.OwnerScope{ID: d.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'project', $2)`, r.ID.UUID(), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if err := e.readProjects(u, d.Runtime()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("before the link: %v, want forbidden", err)
	}
	if _, err := e.roles.Users().Link(e.admin, role.UserPair{RoleID: r.ID, UserID: u}); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := e.readProjects(u, d.Runtime()); err != nil {
		t.Fatalf("with the role: %v, want the gate to pass", err)
	}
	if _, err := e.roles.SoftDelete(e.admin, r.ID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	if err := e.readProjects(u, d.Runtime()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("with the deleted role: %v, want forbidden", err)
	}
}

func TestEveryServedOrderHasAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := rolestore.SpecOf(e.roles)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	userSpec, userOrders := rolestore.UserSpecOf(e.roles)
	searchtest.CheckOrderIndexes(t, e.pool, userSpec, userOrders)
}

func TestRolesComeInTheOrderOfTheirNames(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	prefix := "ord-" + suffix() + "-"
	for _, n := range []string{"b", "c", "a"} {
		if _, err := e.roles.Create(e.admin, role.CreateInput{Name: prefix + n, Scope: role.OwnerScope{ID: d.Runtime()}}); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[query.Direction][]string{query.Asc: {"a", "b", "c"}, query.Desc: {"c", "b", "a"}} {
		res, err := e.roles.GlobalSearch(e.admin, role.SearchInput{
			Filter: role.Filter{Name: &query.StringFilter{StartsWith: &prefix}},
			Order:  []query.Order[role.OrderField]{{Field: role.OrderName, Direction: dir}},
		})
		if err != nil || len(res.Items) != len(want) {
			t.Fatalf("direction %d: %+v, %v", dir, res, err)
		}
		for i, n := range want {
			if res.Items[i].Name != prefix+n {
				t.Errorf("direction %d: item %d = %s, want %s", dir, i, res.Items[i].Name, prefix+n)
			}
		}
	}
}

func TestRoleUsersComeInTheOrderTheyWereGranted(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	r, err := e.roles.Create(e.admin, role.CreateInput{Name: "granted-" + suffix(), Scope: role.OwnerScope{ID: d.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	users := []entity.UserID{e.user(t, d), e.user(t, d), e.user(t, d)}
	for _, u := range users {
		if _, err := e.roles.Users().Link(e.admin, role.UserPair{RoleID: r.ID, UserID: u}); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[query.Direction][]entity.UserID{
		query.Asc:  {users[0], users[1], users[2]},
		query.Desc: {users[2], users[1], users[0]},
	} {
		res, err := e.roles.Users().GlobalSearch(e.admin, role.UserSearchInput{
			Filter: role.UserFilter{RoleID: &query.UUIDFilter{Equals: new(r.ID.UUID())}},
			Order:  []query.Order[role.UserOrderField]{{Field: role.OrderGrantedAt, Direction: dir}},
		})
		if err != nil || len(res.Items) != len(want) {
			t.Fatalf("direction %d: %+v, %v", dir, res, err)
		}
		for i, u := range want {
			if res.Items[i].UserID != u {
				t.Errorf("direction %d: item %d = %v, want %v", dir, i, res.Items[i].UserID, u)
			}
		}
	}
}

// The list of the relations under several roles gives a page for each role the caller may read
// and fails the others.
func TestListByRoleFailsTheRolesTheCallerMayNotRead(t *testing.T) {
	e := newEnv(t)
	d1, d2 := e.domain(t), e.domain(t)
	u := e.user(t, d1)
	readable, err := e.roles.Create(e.admin, role.CreateInput{Name: "reader-" + suffix(), Scope: role.OwnerScope{ID: d1.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.roles.Create(e.admin, role.CreateInput{Name: "other-" + suffix(), Scope: role.OwnerScope{ID: d2.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'role', $2)`, readable.ID.UUID(), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.roles.Users().Link(e.admin, role.UserPair{RoleID: readable.ID, UserID: u}); err != nil {
		t.Fatal(err)
	}
	got, err := e.roles.Users().ListByRole(userCtx(u), role.UserListInput{Roles: []entity.RoleID{readable.ID, other.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Successes) != 1 || got.Successes[0].RoleID != readable.ID || len(got.Successes[0].Page.Items) != 1 {
		t.Errorf("successes = %+v, want the page of the readable role with its user", got.Successes)
	}
	if len(got.Failed) != 1 || got.Failed[0].ID != other.ID || !errors.Is(got.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("failed = %+v, want the other role forbidden", got.Failed)
	}
}

// presetWithRoles makes a role preset and a role of it in each domain.
func (e env) presetWithRoles(t *testing.T, domains ...entity.DomainID) (entity.RolePresetID, []entity.RoleID) {
	t.Helper()
	var presetID uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO role_presets (name, scope_type, auto_assign, auto_assign_to_owner) VALUES ($1, 'domain', false, false) RETURNING id`, "preset-"+suffix()).Scan(&presetID)
	if err != nil {
		t.Fatal(err)
	}
	preset := entity.NewID[entity.RolePresetKind](presetID)
	e.provision(t, preset.Runtime(), e.global)
	var roles []entity.RoleID
	for _, d := range domains {
		var id uuid.UUID
		err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id, role_preset_id) VALUES ($1, 'system', 'ready', 'domain', $2, $3) RETURNING id`,
			"derived-"+suffix(), d.UUID(), presetID).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		r := entity.NewID[entity.RoleKind](id)
		e.provision(t, r.Runtime(), d.Runtime())
		roles = append(roles, r)
	}
	return preset, roles
}

// grant gives the user READ of the entity types by a role of the scope. A role holds the bits on
// the entities created in its own scope: a role of the global scope reads the role presets, and a
// role of a domain reads the roles of that domain.
func (e env) grant(t *testing.T, u entity.UserID, scope entity.RuntimeID, types ...string) {
	t.Helper()
	var roleID uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"holder-"+suffix(), string(scope.Type), scope.UUID).Scan(&roleID)
	if err != nil {
		t.Fatal(err)
	}
	e.provision(t, entity.NewID[entity.RoleKind](roleID).Runtime(), scope)
	for _, typ := range types {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, $2, $3)`, roleID, typ, int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, roleID, u.UUID()); err != nil {
		t.Fatal(err)
	}
}

// ListByPreset gives each preset its own page and total, leaves out the roles the caller may not
// read, and puts a preset the caller may not read in Failed with Forbidden.
func TestListByPresetPagesEachPresetAndLeavesOutTheUnreadable(t *testing.T) {
	e := newEnv(t)
	d1, d2 := e.domain(t), e.domain(t)
	one, _ := e.presetWithRoles(t, d1)
	two, _ := e.presetWithRoles(t, d1, d2)
	in := role.PresetRolesInput{Presets: []entity.RolePresetID{one, two}}
	preset, roleType := string(entity.RolePresetKind{}.Type()), string(role.Type())

	all := e.user(t, e.domain(t))
	e.grant(t, all, e.global, preset)
	e.grant(t, all, d1.Runtime(), roleType)
	e.grant(t, all, d2.Runtime(), roleType)
	got, err := e.roles.ListByPreset(userCtx(all), in)
	if err != nil {
		t.Fatal(err)
	}
	if sizes := sizesOf(got); len(got.Failed) != 0 || sizes[one] != [2]int{1, 1} || sizes[two] != [2]int{2, 2} {
		t.Errorf("(items, total) per preset = %v, failed = %+v, want one (1, 1) and two (2, 2)", sizes, got.Failed)
	}

	onlyD1 := e.user(t, e.domain(t))
	e.grant(t, onlyD1, e.global, preset)
	e.grant(t, onlyD1, d1.Runtime(), roleType)
	left, err := e.roles.ListByPreset(userCtx(onlyD1), in)
	if err != nil {
		t.Fatal(err)
	}
	if sizes := sizesOf(left); len(left.Failed) != 0 || sizes[one] != [2]int{1, 1} || sizes[two] != [2]int{1, 1} {
		t.Errorf("(items, total) per preset = %v, failed = %+v, want the role of the domain without READ left out: one (1, 1) and two (1, 1)", sizes, left.Failed)
	}

	noRoles := e.user(t, e.domain(t))
	e.grant(t, noRoles, e.global, preset)
	none, err := e.roles.ListByPreset(userCtx(noRoles), in)
	if err != nil {
		t.Fatal(err)
	}
	if sizes := sizesOf(none); sizes[one] != [2]int{0, 0} || sizes[two] != [2]int{0, 0} {
		t.Errorf("a caller without READ of the roles got %v, want empty pages", sizes)
	}

	stranger, err := e.roles.ListByPreset(userCtx(e.user(t, e.domain(t))), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(stranger.Successes) != 0 || len(stranger.Failed) != 2 || !errors.Is(stranger.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("stranger = %+v, want both presets forbidden", stranger)
	}
}

// sizesOf is the (items, total) of the page of each preset.
func sizesOf(l role.PresetRolesLists) map[entity.RolePresetID][2]int {
	out := map[entity.RolePresetID][2]int{}
	for _, p := range l.Successes {
		out[p.PresetID] = [2]int{len(p.Page.Items), p.Page.Total}
	}
	return out
}

// The role id of a permission in a relation filter applies together with the join of the
// permission to the role: another role id matches no role.
func TestSearchPermissionsRelationKeepsTheRoleID(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	mine, err := e.roles.Create(e.admin, role.CreateInput{Name: "mine-" + suffix(), Scope: role.OwnerScope{ID: d.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.roles.Create(e.admin, role.CreateInput{Name: "other-" + suffix(), Scope: role.OwnerScope{ID: d.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []role.Role{mine, other} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'role', $2)`, r.ID.UUID(), int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
	}
	search := func(permissionRole entity.RoleID) []string {
		t.Helper()
		id := permissionRole.UUID()
		name := "mine-"
		res, err := e.roles.GlobalSearch(e.admin, role.SearchInput{Filter: role.Filter{
			Name:        &query.StringFilter{StartsWith: &name},
			Permissions: &role.PermissionRelation{Some: &role.PermissionFilter{RoleID: &query.UUIDFilter{Equals: &id}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(res.Items))
		for i, r := range res.Items {
			names[i] = r.Name
		}
		return names
	}
	if got := search(mine.ID); len(got) != 1 || got[0] != mine.Name {
		t.Errorf("the role id of the role = %v, want the role", got)
	}
	if got := search(other.ID); len(got) != 0 {
		t.Errorf("the role id of another role = %v, want no role", got)
	}
}

// The rolePreset filter reads the preset a role was made from: some names the roles of the
// preset, none the others, exists false the roles made from no preset.
func TestRolePresetRelationFilter(t *testing.T) {
	e := newEnv(t)
	d1, d2 := e.domain(t), e.domain(t)
	presetA, rolesA := e.presetWithRoles(t, d1, d2)
	_, rolesB := e.presetWithRoles(t, d1)
	custom, err := e.roles.Create(e.admin, role.CreateInput{Name: "custom-" + suffix(), Scope: role.OwnerScope{ID: d1.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(f role.Filter) map[entity.RoleID]bool {
		res, err := e.roles.GlobalSearch(e.admin, role.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := map[entity.RoleID]bool{}
		for _, r := range res.Items {
			out[r.ID] = true
		}
		return out
	}
	byA := &query.UUIDFilter{Equals: new(presetA.UUID())}
	some := ids(role.Filter{RolePreset: &role.PresetRelation{Some: &role.PresetFilter{EntityID: byA}}})
	if len(some) != len(rolesA) || !some[rolesA[0]] || !some[rolesA[1]] {
		t.Errorf("some = %v, want the roles of the preset %v", some, rolesA)
	}
	none := ids(role.Filter{RolePreset: &role.PresetRelation{None: &role.PresetFilter{EntityID: byA}}})
	if none[rolesA[0]] || none[rolesA[1]] || !none[rolesB[0]] || !none[custom.ID] {
		t.Errorf("none = %v, want every role but those of the preset", none)
	}
	every := ids(role.Filter{RolePreset: &role.PresetRelation{Every: &role.PresetFilter{EntityID: byA}}})
	if !every[rolesA[0]] || every[rolesB[0]] || !every[custom.ID] {
		t.Errorf("every = %v, want the roles of the preset and the roles with no preset", every)
	}
	noPreset := ids(role.Filter{RolePreset: &role.PresetRelation{Exists: new(false)}})
	if !noPreset[custom.ID] || noPreset[rolesA[0]] || noPreset[rolesB[0]] {
		t.Errorf("exists false = %v, want the roles made from no preset", noPreset)
	}
	if _, err := e.roles.GlobalSearch(e.admin, role.SearchInput{Filter: role.Filter{RolePreset: &role.PresetRelation{Some: &role.PresetFilter{}}}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty some = %v, want InvalidInput", err)
	}

	// A deleted preset is not related unless a filter names the state, and a mode that names it
	// does not lift the ready limit of another mode.
	if _, err := e.pool.Exec(t.Context(), `UPDATE role_presets SET state = 'deleted', deleted_at = now() WHERE id = $1`, presetA.UUID()); err != nil {
		t.Fatal(err)
	}
	if got := ids(role.Filter{RolePreset: &role.PresetRelation{Some: &role.PresetFilter{EntityID: byA}}}); got[rolesA[0]] {
		t.Errorf("some on a deleted preset = %v, want none of its roles", got)
	}
	if got := ids(role.Filter{RolePreset: &role.PresetRelation{Exists: new(false)}}); !got[rolesA[0]] || !got[custom.ID] {
		t.Errorf("exists false = %v, want the roles of the deleted preset and of no preset", got)
	}
	deleted := lifecycle.State("deleted")
	named := &query.EnumFilter[lifecycle.State]{Equals: &deleted}
	if got := ids(role.Filter{RolePreset: &role.PresetRelation{Some: &role.PresetFilter{EntityID: byA, State: named}}}); !got[rolesA[0]] || got[rolesB[0]] {
		t.Errorf("some with the state = %v, want the roles of the deleted preset", got)
	}
	mixed := ids(role.Filter{RolePreset: &role.PresetRelation{
		Some: &role.PresetFilter{EntityID: byA, State: named},
		None: &role.PresetFilter{EntityID: byA},
	}})
	if !mixed[rolesA[0]] {
		t.Errorf("mixed = %v, want none to keep its ready limit while some names the state", mixed)
	}
}

// A scoped search relates only the role presets the caller may read: a preset it may not read is
// no preset, and the filter is not rejected. The same holds inside a nested Or.
func TestScopedRolePresetRelationSeesOnlyTheReadablePresets(t *testing.T) {
	e := newEnv(t)
	d := e.domain(t)
	u := e.user(t, d)
	_, derived := e.presetWithRoles(t, d)
	custom, err := e.roles.Create(e.admin, role.CreateInput{Name: "custom-" + suffix(), Scope: role.OwnerScope{ID: d.Runtime()}})
	if err != nil {
		t.Fatal(err)
	}
	e.grant(t, u, d.Runtime(), string(role.Type()))
	ctx := userCtx(u)
	scope := []role.Scope{{ID: d.Runtime()}}
	ids := func(f role.Filter) map[entity.RoleID]bool {
		res, err := e.roles.ScopedSearch(ctx, scope, role.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := map[entity.RoleID]bool{}
		for _, r := range res.Items {
			out[r.ID] = true
		}
		return out
	}
	hasPreset := role.Filter{RolePreset: &role.PresetRelation{Exists: new(true)}}
	noPreset := role.Filter{RolePreset: &role.PresetRelation{Exists: new(false)}}
	nested := role.Filter{Or: []role.Filter{hasPreset}}

	if got := ids(hasPreset); len(got) != 0 {
		t.Errorf("exists true before the READ of the preset = %v, want none: the preset is no preset", got)
	}
	if got := ids(nested); len(got) != 0 {
		t.Errorf("nested exists true before the READ of the preset = %v, want none", got)
	}
	if got := ids(noPreset); !got[derived[0]] || !got[custom.ID] {
		t.Errorf("exists false before the READ of the preset = %v, want every role of the scope", got)
	}

	e.grant(t, u, e.global, string(entity.RolePresetKind{}.Type()))
	if got := ids(hasPreset); !got[derived[0]] || got[custom.ID] {
		t.Errorf("exists true after the READ of the preset = %v, want the role made from the preset", got)
	}
	if got := ids(nested); !got[derived[0]] || got[custom.ID] {
		t.Errorf("nested exists true after the READ of the preset = %v, want the role made from the preset", got)
	}
	if got := ids(noPreset); got[derived[0]] || !got[custom.ID] {
		t.Errorf("exists false after the READ of the preset = %v, want the role made from no preset", got)
	}
}
