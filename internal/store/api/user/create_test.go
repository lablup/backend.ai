package userstore_test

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
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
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
	s, err := userstore.New(userstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
		Hasher:   userstore.PBKDF2Hasher{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, admin: adminCtx(), store: s}
}

// provisionPolicies gives the policies of newEnv the permission graph node their store makes.
func provisionPolicies(t *testing.T, pool *pgxpool.Pool, global entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, id := range policyIDs(t, tx, `SELECT id FROM resource_policies`) {
		if err := graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ResourcePolicyKind](id).Runtime(), []entity.RuntimeID{global}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range policyIDs(t, tx, `SELECT id FROM storage_policies`) {
		if err := graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.StoragePolicyKind](id).Runtime(), []entity.RuntimeID{global}); err != nil {
			t.Fatal(err)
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

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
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

func TestCreateWithTheOptionalFieldsLeftOutTakesTheDefaults(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name})
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != user.DefaultRole || u.IsActive != user.DefaultIsActive || u.EmailVerified != user.DefaultEmailVerified {
		t.Errorf("user = role %q active %v verified %v, want the defaults", u.Role, u.IsActive, u.EmailVerified)
	}
}

func TestCreateWithoutAPasswordMakesAPersonalProjectOwnedByTheUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true)})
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
		DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true),
		ProjectIDs: []entity.ProjectID{project},
	})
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
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true), ProjectIDs: ids})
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

// actorWithCreate adds a user and gives it a role of the domain that holds CREATE of the user
// type, so it passes the gate of the create and no gate of a project.
func (e env) actorWithCreate(t *testing.T, d entity.DomainID) context.Context {
	t.Helper()
	return e.actorWith(t, d, rbac.PermissionCreate)
}

// actorWith is the context of a user of the domain who holds the permissions on the users of
// the domain.
func (e env) actorWith(t *testing.T, d entity.DomainID, perms ...rbac.Permission) context.Context {
	t.Helper()
	name := "a" + suffix()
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
	var role uuid.UUID
	err = e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'domain', $2) RETURNING id`, "role-"+name, d.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'user', $2, true)`, role, int16(p)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id, role); err != nil {
		t.Fatal(err)
	}
	return actorCtx(entity.NewID[entity.UserKind](id), rbac.User)
}

// The join of a project has its own gate: an actor that may create users in the domain and
// holds no permission on the project is refused there. The refusal is audited as an error.
func TestCreateByAUserWithoutTheJoinPermissionIsForbidden(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	general := e.project(t, d, "general")
	actor := e.actorWithCreate(t, d)
	create := func(ids ...entity.ProjectID) error {
		name := "u" + suffix()
		_, err := e.store.Create(actor, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true), ProjectIDs: ids})
		return err
	}
	err := create()
	if err != nil {
		t.Fatalf("create without a join: %v", err)
	}
	err = create(general)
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
	var policy uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT resource_policy_id FROM projects WHERE id = $1`, personal).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	if !e.reaches(t, entity.NewID[entity.ProjectKind](personal).Runtime(), entity.NewID[entity.ResourcePolicyKind](policy).Runtime()) {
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
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, sha256($2::text::bytea), now() + interval '1 hour')`, u.ID.UUID(), suffix()); err != nil {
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
	var preset uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO role_presets (name, scope_type, auto_assign_to_owner) VALUES ($1, 'project', true) RETURNING id`, "owner-"+suffix()).Scan(&preset)
	if err != nil {
		t.Fatal(err)
	}
	u := e.create(t, d)
	n := e.count(t, `SELECT count(*) FROM role_user_relations ur JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = $1 AND r.role_preset_id = $2 AND r.scope_type = 'project'
		AND r.scope_id = (SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal')`, u.ID.UUID(), preset)
	if n != 1 {
		t.Fatalf("the owner holds the role of the preset %d times, want 1", n)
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
	_, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true)})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Conflict {
		t.Fatalf("err = %v, want conflict", err)
	}
}

func TestCreateInADomainThatDoesNotExistIsNotFound(t *testing.T) {
	e := newEnv(t)
	name := "u" + suffix()
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	_, err := e.store.Create(e.admin, user.CreateInput{DomainID: missing, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true)})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.NotFound {
		t.Fatalf("err = %v, want not found", err)
	}
}

// A not operator on a column that may be NULL returns the rows with NULL in it.
func TestSearchNotOperatorsKeepTheNullRows(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	for _, fullName := range []any{nil, "Full Name"} {
		name := "u" + suffix()
		_, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
			VALUES ($1::text, 0, 0, 0, 0)`, name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.pool.Exec(t.Context(), `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, full_name)
			SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', $3
			FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp`, name, d.UUID(), fullName)
		if err != nil {
			t.Fatal(err)
		}
	}
	other := uuid.Must(uuid.NewV7())
	text := "nothing"
	for name, f := range map[string]user.Filter{
		"full name notEquals":   {FullName: &query.StringFilter{NotEquals: &text}},
		"full name notIn":       {FullName: &query.StringFilter{NotIn: []string{text}}},
		"storage profile not":   {StorageProfileID: &query.UUIDFilter{NotEquals: &other}},
		"session profile notIn": {SessionProfileID: &query.UUIDFilter{NotIn: []uuid.UUID{other}}},
	} {
		f.DomainID = &query.UUIDFilter{Equals: ptr(d.UUID())}
		res, err := e.store.GlobalSearch(e.admin, user.SearchInput{Filter: f})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Items) != 2 {
			t.Errorf("%s: %d users, want 2 with the NULL rows", name, len(res.Items))
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := userstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func (e env) createInput(d entity.DomainID, name string) user.CreateInput {
	return user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser), IsActive: ptr(true)}
}

func TestPartialBulkCreateAnswersEachItemAndKeepsTheSuccessesPersonalProject(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	first, second := "u"+suffix(), "u"+suffix()
	res, err := e.store.PartialBulkCreate(e.admin, []user.CreateInput{
		e.createInput(d, first),
		e.createInput(d, first),
		e.createInput(d, second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || len(res.Failed) != 1 || res.Failed[0].ID != 1 {
		t.Fatalf("successes = %d, failed = %+v, want 2 successes and item 1 failed", len(res.Successes), res.Failed)
	}
	var ec *errcode.Error
	if !errorsAs(res.Failed[0].Err, &ec) || ec.Kind != errcode.Conflict {
		t.Fatalf("the duplicate item = %v, want conflict", res.Failed[0].Err)
	}
	for _, u := range res.Successes {
		n := e.count(t, `SELECT count(*) FROM projects WHERE creator_id = $1 AND type = 'personal' AND name = $2`, u.ID.UUID(), u.Username)
		if n != 1 {
			t.Errorf("personal projects of %s = %d, want 1", u.Username, n)
		}
	}
}

func TestPartialBulkCreateRejectsNoItemAndTooManyItems(t *testing.T) {
	e := newEnv(t)
	for name, items := range map[string][]user.CreateInput{
		"no item":        nil,
		"over the limit": make([]user.CreateInput, user.MaxBulkItems+1),
	} {
		_, err := e.store.PartialBulkCreate(e.admin, items)
		var ec *errcode.Error
		if !errorsAs(err, &ec) || ec.Kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want bad request", name, err)
		}
	}
}

func TestUnblockLoginClearsTheRecordsOfTheEmailAndTheUsername(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	other := "other-" + suffix()
	for _, name := range []string{u.Email, u.Username, other} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_failures (kind, provider_slug, login_name, client_ip, fail_count, expires_at)
VALUES ('credential', 'password', $1, '192.0.2.1', 10, now() + interval '1 hour')`, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_failures (kind, user_id, client_ip, fail_count, expires_at)
VALUES ('second_factor', $1, '192.0.2.1', 10, now() + interval '1 hour')`, u.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	external := "uid-" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_failures (kind, provider_slug, login_name, user_id, client_ip, fail_count, expires_at)
VALUES ('credential', 'ldap', $1, $2, '192.0.2.1', 10, now() + interval '1 hour')`, external, u.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.UnblockLogin(e.admin, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID {
		t.Fatalf("user = %v, want %v", got.ID, u.ID)
	}
	if n := e.count(t, `SELECT count(*) FROM login_failures WHERE login_name IN ($1, $2)`, u.Email, u.Username); n != 0 {
		t.Fatalf("records of the user = %d, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_failures WHERE user_id = $1`, u.ID.UUID()); n != 0 {
		t.Fatalf("second factor records of the user = %d, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_failures WHERE login_name = $1`, external); n != 0 {
		t.Fatalf("records of the external name tied to the user = %d, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_failures WHERE login_name = $1`, other); n != 1 {
		t.Fatalf("records of another name = %d, want 1", n)
	}
}

func TestUnblockLoginByANonAdministratorIsForbidden(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	_, err := e.store.UnblockLogin(actorCtx(u.ID, rbac.User), u.ID)
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Forbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestUnblockLoginOfAMissingUserIsNotFound(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.UnblockLogin(e.admin, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.NotFound {
		t.Fatalf("err = %v, want not found", err)
	}
}

// The unblock writes one audit entry: the success names the user, the refusal names no target.
func TestUnblockLoginWritesOneAuditEntry(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	const q = `SELECT count(*) FROM audit_logs WHERE action_name = 'unblock_user_login' AND status = $1 AND entity_id IS NOT DISTINCT FROM $2`
	if _, err := e.store.UnblockLogin(actorCtx(u.ID, rbac.User), u.ID); err == nil {
		t.Fatal("a user unblocked its own login")
	}
	if n := e.count(t, q, "denied", nil); n != 1 {
		t.Fatalf("refusal entries without a target = %d, want 1", n)
	}
	if _, err := e.store.UnblockLogin(e.admin, u.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, q, "success", u.ID.UUID()); n != 1 {
		t.Fatalf("success entries of the user = %d, want 1", n)
	}
}
