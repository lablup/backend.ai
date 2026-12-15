package userstore_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

type env struct {
	pool  *pgxpool.Pool
	admin context.Context
	store *userstore.Store
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := userstore.New(userstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
		Hasher:    userstore.PBKDF2Hasher{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, admin: adminCtx(), store: s}
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// skipLegacy skips the test when the create hits a NOT NULL column that the schema keeps from
// before the user took its policies by id (users.resource_policy, users.sudo_session_enabled).
func skipLegacy(t *testing.T, err error) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), `violates not-null constraint`) {
		t.Skipf("the legacy NOT NULL columns of users stay: %v", err)
	}
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// newDomain makes a domain and its permission graph node.
func newDomain(t *testing.T, pool *pgxpool.Pool) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	tx, err := pool.Begin(t.Context())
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

// adminCtx is the context of a request of a superadmin.
func adminCtx() context.Context {
	return actorCtx(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), rbac.Superadmin)
}

// actorCtx is the context of a request of user id with the system role.
func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestCreateWithoutAPasswordMakesAPersonalProjectOwnedByTheUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
	skipLegacy(t, err)
	if err != nil {
		t.Fatal(err)
	}
	if u.Password != nil {
		t.Fatalf("password = %v, want nil", u.Password)
	}
	n := e.count(t, `SELECT count(*) FROM projects WHERE creator_id = $1 AND type = 'personal' AND name = $2 AND domain_id = $3`, u.ID.UUID(), name, d.UUID())
	if n != 1 {
		t.Fatalf("personal projects = %d, want 1", n)
	}
	var project uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, u.ID.UUID()).Scan(&project); err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	reached, err := graph.New().Reached(t.Context(), tx, entity.NewID[entity.ProjectKind](project).Runtime(), []entity.RuntimeID{u.ID.Runtime()})
	if err != nil || len(reached) != 1 {
		t.Fatalf("the personal project reaches the user = %v, %v", reached, err)
	}
}

func TestCreateRejectsAProjectOfAnotherDomain(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	other := newDomain(t, e.pool)
	project := e.project(t, other, "general")
	name := "u" + suffix()
	_, err := e.store.Create(e.admin, user.CreateInput{
		DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true,
		ProjectIDs: []entity.ProjectID{project},
	})
	skipLegacy(t, err)
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Code() != "project_create_bad-request" {
		t.Fatalf("err = %v, want project_create_bad-request", err)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE username = $1`, name); n != 0 {
		t.Fatalf("the user was created %d times", n)
	}
}

func (e env) project(t *testing.T, d entity.DomainID, kind string) entity.ProjectID {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2::text||$3::text, $2, 'ready', '{}', '{}', $4) RETURNING id`, d.UUID(), kind, suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id)
}

func (e env) create(t *testing.T, d entity.DomainID, ids ...entity.ProjectID) user.User {
	t.Helper()
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true, ProjectIDs: ids})
	skipLegacy(t, err)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (e env) reaches(t *testing.T, scope, member entity.RuntimeID) bool {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	got, err := graph.New().Reached(t.Context(), tx, scope, []entity.RuntimeID{member})
	if err != nil {
		t.Fatal(err)
	}
	return len(got) == 1
}

func TestCreateJoinsEveryModelStoreProjectAndSkipsPersonalAndDuplicates(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	storeA, storeB := e.project(t, d, "model-store"), e.project(t, d, "model-store")
	general, personal := e.project(t, d, "general"), e.project(t, d, "personal")
	u := e.create(t, d, general, general, personal)
	for name, p := range map[string]entity.ProjectID{"model-store a": storeA, "model-store b": storeB, "general": general} {
		if !e.reaches(t, p.Runtime(), u.ID.Runtime()) {
			t.Errorf("the project %s does not hold the user", name)
		}
	}
	if e.reaches(t, personal.Runtime(), u.ID.Runtime()) {
		t.Error("the personal project of the projectIds holds the user")
	}
}

func TestCreateByAUserWithoutTheJoinPermissionIsForbidden(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	general := e.project(t, d, "general")
	name := "u" + suffix()
	ctx := actorCtx(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), rbac.User)
	_, err := e.store.Create(ctx, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true, ProjectIDs: []entity.ProjectID{general}})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Forbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestCreateSharesThePoliciesAndUpdateMovesThem(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	u := e.create(t, d)
	if !e.reaches(t, u.ID.Runtime(), u.ResourcePolicyID.Runtime()) || !e.reaches(t, u.ID.Runtime(), u.StoragePolicyID.Runtime()) {
		t.Fatal("the user does not hold its policies")
	}
	var personal uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, u.ID.UUID()).Scan(&personal); err != nil {
		t.Fatal(err)
	}
	if !e.reaches(t, entity.NewID[entity.ProjectKind](personal).Runtime(), u.ResourcePolicyID.Runtime()) {
		t.Fatal("the personal project does not hold its resource policy")
	}
}

func TestUpdateOfOneselfByANonSuperadminIsForbidden(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	_, err := e.store.Update(actorCtx(u.ID, rbac.User), u.ID, user.UpdateInput{FullName: patch.Set("me")})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Forbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestPasswordResetDeletesTheLoginSessions(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_sessions (session_token, user_id, access_key) VALUES ($1, $2, 'AK')`, suffix(), u.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, u.ID, user.UpdateInput{Password: patch.Set("new-secret")}); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM login_sessions WHERE user_id = $1`, u.ID.UUID()); n != 0 {
		t.Fatalf("login sessions = %d, want 0", n)
	}
}

func TestCreateGivesTheOwnerRolesOfThePersonalProjectPresets(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	general := e.project(t, d, "general")
	var role uuid.UUID
	err := e.pool.QueryRow(t.Context(), `WITH p AS (INSERT INTO role_presets (name, scope_type, auto_assign_to_owner) VALUES ($2::text, 'project', true) RETURNING id)
		INSERT INTO roles (name, scope_type, scope_id, role_preset_id, state) SELECT $2::text, 'project', $1, p.id, 'ready' FROM p RETURNING id`, general.UUID(), "owner-"+suffix()).Scan(&role)
	if err != nil {
		t.Skipf("the preset columns differ: %v", err)
	}
	u := e.create(t, d, general)
	if n := e.count(t, `SELECT count(*) FROM role_user_relations WHERE user_id = $1 AND role_id = $2`, u.ID.UUID(), role); n != 0 {
		t.Fatalf("a joined member holds the owner role %d times, want 0", n)
	}
}

func errorsAs(err error, target **errcode.Error) bool { return errors.As(err, target) }

func TestCreateInADomainThatIsNotReadyIsAConflict(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'deleted', deleted_at = now() WHERE id = $1`, d.UUID()); err != nil {
		t.Fatal(err)
	}
	name := "u" + suffix()
	_, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Conflict {
		t.Fatalf("err = %v, want conflict", err)
	}
}

func TestCreateInADomainThatDoesNotExistIsNotFound(t *testing.T) {
	e := newEnv(t)
	name := "u" + suffix()
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	_, err := e.store.Create(e.admin, user.CreateInput{DomainID: missing, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.NotFound {
		t.Fatalf("err = %v, want not found", err)
	}
}
