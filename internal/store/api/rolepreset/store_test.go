package rolepresetstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	rolepresetstore "github.com/lablup/backend.ai/internal/store/api/rolepreset"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

type env struct {
	pool    *pgxpool.Pool
	presets *rolepresetstore.Store
	gate    *rbacstore.Gate
	global  entity.RuntimeID
	admin   context.Context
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
	presets, err := rolepresetstore.New(rolepresetstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, presets: presets, gate: gate, global: singletons.Global, admin: adminCtx()}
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
	return entity.NewID[entity.UserKind](id)
}

// A permission added to a preset reaches the user that holds a role derived from it: the gate
// refuses before the change and passes after it. The rename of the preset reaches the role too.
func TestAPermissionAddedToAPresetReachesTheUsersOfItsRoles(t *testing.T) {
	e := newEnv(t)
	preset, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "viewer-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	d := e.domain(t)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionPresetRoles(t.Context(), tx, d.Runtime(), graph.RoleTemplate{ScopeName: "home"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	var derived uuid.UUID
	err = e.pool.QueryRow(t.Context(), `SELECT id FROM roles WHERE role_preset_id = $1 AND scope_id = $2`, preset.ID.UUID(), d.UUID()).Scan(&derived)
	if err != nil {
		t.Fatalf("the role derived from the preset: %v", err)
	}
	u := e.user(t, d)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, derived, u.UUID()); err != nil {
		t.Fatal(err)
	}
	if err := e.readProjects(u, d.Runtime()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("before the change: %v, want forbidden", err)
	}
	res, err := e.presets.AddPermissions(e.admin, preset.ID, []rolepreset.PermissionItem{{EntityType: string(entity.ProjectKind{}.Type()), Bit: rbac.PermissionRead}})
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("add = %+v, %v", res, err)
	}
	if err := e.readProjects(u, d.Runtime()); err != nil {
		t.Fatalf("after the change: %v, want the gate to pass", err)
	}
	name := "renamed-" + suffix()
	if _, err := e.presets.Update(e.admin, preset.ID, rolepreset.UpdateInput{Name: &name}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := e.presets.RemovePermissions(e.admin, []uuid.UUID{res.Successes[0].ID}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := e.readProjects(u, d.Runtime()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("after the removal: %v, want forbidden", err)
	}
}

func TestEveryServedOrderHasAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := rolepresetstore.SpecOf(e.presets)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestPresetsComeInTheOrderOfTheirNames(t *testing.T) {
	e := newEnv(t)
	prefix := "ord-" + suffix() + "-"
	for _, n := range []string{"b", "c", "a"} {
		if _, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: prefix + n, ScopeType: entity.DomainKind{}.Type()}); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[query.Direction][]string{query.Asc: {"a", "b", "c"}, query.Desc: {"c", "b", "a"}} {
		res, err := e.presets.GlobalSearch(e.admin, rolepreset.SearchInput{
			Filter: rolepreset.Filter{Name: &query.StringFilter{StartsWith: &prefix}},
			Order:  []query.Order[rolepreset.OrderField]{{Field: rolepreset.OrderName, Direction: dir}},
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

func adminCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// A bulk remove of several permission presets of one preset takes every permission off the roles
// made from it. It covers the case where every item succeeds: an item that fails is not tried.
func TestBulkRemoveOfSeveralPermissionPresetsReachesTheDerivedRoles(t *testing.T) {
	e := newEnv(t)
	preset, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "viewer-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	d := e.domain(t)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionPresetRoles(t.Context(), tx, d.Runtime(), graph.RoleTemplate{ScopeName: "home"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	items := []rolepreset.PermissionItem{
		{EntityType: string(entity.ProjectKind{}.Type()), Bit: rbac.PermissionRead},
		{EntityType: string(entity.ProjectKind{}.Type()), Bit: rbac.PermissionUpdate},
		{EntityType: string(entity.UserKind{}.Type()), Bit: rbac.PermissionRead},
	}
	added, err := e.presets.AddPermissions(e.admin, preset.ID, items)
	if err != nil || len(added.Successes) != len(items) {
		t.Fatalf("add = %+v, %v", added, err)
	}
	count := func() int {
		var n int
		err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM permissions p JOIN roles r ON r.id = p.role_id WHERE r.role_preset_id = $1 AND r.scope_id = $2`, preset.ID.UUID(), d.UUID()).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != len(items) {
		t.Fatalf("permissions of the derived role = %d, want %d", n, len(items))
	}
	ids := make([]uuid.UUID, len(added.Successes))
	for i, p := range added.Successes {
		ids[i] = p.ID
	}
	res, err := e.presets.RemovePermissions(e.admin, ids)
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("remove = %+v, %v", res, err)
	}
	if n := count(); n != 0 {
		t.Fatalf("permissions of the derived role after the remove = %d, want 0", n)
	}
}

// readerOfPresets is a user of a domain that holds READ of the role presets by a role of the global
// scope.
func (e env) readerOfPresets(t *testing.T) entity.UserID {
	t.Helper()
	u := e.user(t, e.domain(t))
	var roleID uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"preset-reader-"+suffix(), string(e.global.Type), e.global.UUID).Scan(&roleID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.RoleKind](roleID).Runtime(), []entity.RuntimeID{e.global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'role_preset', $2)`, roleID, int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, roleID, u.UUID()); err != nil {
		t.Fatal(err)
	}
	return u
}

// ListPermissions gives each preset its own page and total, and puts a preset the caller may not
// read in Failed with Forbidden.
func TestListPermissionsPagesEachPresetAndFailsTheUnreadable(t *testing.T) {
	e := newEnv(t)
	few, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "few-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	many, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "many-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	project := string(entity.ProjectKind{}.Type())
	if _, err := e.presets.AddPermissions(e.admin, few.ID, []rolepreset.PermissionItem{{EntityType: project, Bit: rbac.PermissionRead}}); err != nil {
		t.Fatal(err)
	}
	items := []rolepreset.PermissionItem{
		{EntityType: project, Bit: rbac.PermissionRead},
		{EntityType: project, Bit: rbac.PermissionUpdate},
		{EntityType: string(entity.UserKind{}.Type()), Bit: rbac.PermissionRead},
	}
	if _, err := e.presets.AddPermissions(e.admin, many.ID, items); err != nil {
		t.Fatal(err)
	}
	limit := 2
	in := rolepreset.PermissionListInput{Presets: []entity.RolePresetID{few.ID, many.ID}, Page: query.Page{Limit: &limit}}
	got, err := e.presets.ListPermissions(userCtx(e.readerOfPresets(t)), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Failed) != 0 || len(got.Successes) != 2 {
		t.Fatalf("lists = %+v, want both presets", got)
	}
	sizes := map[entity.RolePresetID][2]int{}
	for _, l := range got.Successes {
		sizes[l.PresetID] = [2]int{len(l.Page.Items), l.Page.Total}
	}
	if sizes[few.ID] != [2]int{1, 1} || sizes[many.ID] != [2]int{2, 3} {
		t.Errorf("(items, total) per preset = %v, want few (1, 1) and many (2, 3)", sizes)
	}
	stranger, err := e.presets.ListPermissions(userCtx(e.user(t, e.domain(t))), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(stranger.Successes) != 0 || len(stranger.Failed) != 2 || !errors.Is(stranger.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("stranger = %+v, want both presets forbidden", stranger)
	}
}

// A preset id in the filter of ListPermissions applies together with the preset the page is
// of: another preset id leaves the permissions of the page out.
func TestListPermissionsKeepsThePresetIDOfTheFilter(t *testing.T) {
	e := newEnv(t)
	mine, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "mine-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "other-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	item := []rolepreset.PermissionItem{{EntityType: string(entity.ProjectKind{}.Type()), Bit: rbac.PermissionRead}}
	if _, err := e.presets.AddPermissions(e.admin, mine.ID, item); err != nil {
		t.Fatal(err)
	}
	list := func(filterID entity.RolePresetID) int {
		t.Helper()
		id := filterID.UUID()
		got, err := e.presets.ListPermissions(e.admin, rolepreset.PermissionListInput{
			Presets: []entity.RolePresetID{mine.ID},
			Filter:  rolepreset.PermissionFilter{PresetID: &query.UUIDFilter{Equals: &id}},
		})
		if err != nil || len(got.Successes) != 1 {
			t.Fatalf("ListPermissions() = %+v, %v", got, err)
		}
		return len(got.Successes[0].Page.Items)
	}
	if n := list(mine.ID); n != 1 {
		t.Errorf("the id of the preset of the page = %d permissions, want 1", n)
	}
	if n := list(other.ID); n != 0 {
		t.Errorf("the id of another preset = %d permissions, want 0", n)
	}
}

// scope_admin is held by a role of a domain or a project: a preset of another scope type takes it
// as neither a create, an add nor a replace.
func TestScopeAdminIsInvalidInAPresetOfAUserScope(t *testing.T) {
	e := newEnv(t)
	item := rolepreset.PermissionItem{EntityType: permission.ScopeAdmin, Bit: rbac.PermissionUpdate}
	if _, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "u-" + suffix(), ScopeType: entity.UserKind{}.Type(), Permissions: []rolepreset.PermissionItem{item}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("create: %v, want invalid input", err)
	}
	user, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "u-" + suffix(), ScopeType: entity.UserKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.presets.AddPermissions(e.admin, user.ID, []rolepreset.PermissionItem{item}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("add: %v, want invalid input", err)
	}
	if _, err := e.presets.ReplacePermissions(e.admin, user.ID, []rolepreset.PermissionItem{item}, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("replace: %v, want invalid input", err)
	}
	domain, err := e.presets.Create(e.admin, rolepreset.CreateInput{Name: "d-" + suffix(), ScopeType: entity.DomainKind{}.Type()})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := e.presets.AddPermissions(e.admin, domain.ID, []rolepreset.PermissionItem{item}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("add to a domain preset = %+v, %v", res, err)
	}
}
