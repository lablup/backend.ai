package bootstrapscriptstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	bootstrapscriptstore "github.com/lablup/backend.ai/internal/store/api/bootstrapscript"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *bootstrapscriptstore.Store
	admin context.Context
	// other is a user with no role: not the owner of the scripts.
	other context.Context
	user  entity.UserID
}

func ctxOf(id entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := bootstrapscriptstore.New(bootstrapscriptstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, store: s}
	e.user = insertFixture(t, pool).user
	e.admin = ctxOf(e.user, rbac.Superadmin)
	e.other = ctxOf(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), rbac.User)
	return e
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
	name := "bs-" + uuid.Must(uuid.NewV7()).String()[:8]
	var domainID, userID, projectID uuid.UUID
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
	if _, err := pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, "pp-"+name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domainID, name, "pp-"+name).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	f := fixture{entity.NewID[entity.DomainKind](domainID), entity.NewID[entity.UserKind](userID), entity.NewID[entity.ProjectKind](projectID)}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := graph.New().ProvisionGlobal(ctx, tx, f.user.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

// grantUser gives the user a role of its own scope that holds the bits on the users.
func (e *env) grantUser(t *testing.T, bits ...rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('owner-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1) RETURNING id`, e.user.UUID()).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, b := range bits {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'user', $2, true)`, role, int16(b)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, e.user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

func (e *env) create(t *testing.T, script string) bootstrapscript.Script {
	t.Helper()
	s, err := e.store.Create(e.admin, bootstrapscript.CreateInput{UserID: e.user, Script: script})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return s
}

func (e *env) revisions(t *testing.T, id entity.BootstrapScriptID) []bootstrapscript.Revision {
	t.Helper()
	res, err := e.store.SearchRevisions(e.admin, id, bootstrapscript.RevisionSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

func TestCreateStoresTheNormalizedScriptAsRevisionOne(t *testing.T) {
	e := newEnv(t)
	s := e.create(t, "  echo a\r\necho b\r\n\n")
	got, err := e.store.Get(e.admin, s.ID)
	if err != nil || got.IsDefault || got.UserID != e.user || got.LatestRevisionID != s.LatestRevisionID {
		t.Fatalf("get = %+v, %v; want a script that is not the default with its first revision", got, err)
	}
	revs := e.revisions(t, s.ID)
	if len(revs) != 1 || revs[0].RevisionNumber != 1 || revs[0].Script != "echo a\necho b" {
		t.Fatalf("revisions = %+v, want revision 1 with the normalized script", revs)
	}
}

func TestAddRevisionKeepsTheOldRevision(t *testing.T) {
	e := newEnv(t)
	s := e.create(t, "a")
	rev, err := e.store.AddRevision(e.admin, s.ID, bootstrapscript.RevisionInput{Script: "b"})
	if err != nil || rev.RevisionNumber != 2 {
		t.Fatalf("add revision = %+v, %v; want revision 2", rev, err)
	}
	got, err := e.store.Get(e.admin, s.ID)
	if err != nil || got.LatestRevisionID != rev.ID {
		t.Fatalf("get = %+v, %v; want the new revision as the latest", got, err)
	}
	scripts := map[int32]string{}
	for _, r := range e.revisions(t, s.ID) {
		scripts[r.RevisionNumber] = r.Script
	}
	if len(scripts) != 2 || scripts[1] != "a" || scripts[2] != "b" {
		t.Errorf("revisions = %v, want 1 -> a and 2 -> b", scripts)
	}
}

func TestSwitchUnsetAndPurgeOfTheDefault(t *testing.T) {
	e := newEnv(t)
	first, second := e.create(t, "a"), e.create(t, "b")
	if got, err := e.store.SwitchDefault(e.admin, first.ID); err != nil || !got.IsDefault {
		t.Fatalf("switch = %+v, %v; want the first script as the default", got, err)
	}
	if got, err := e.store.SwitchDefault(e.admin, second.ID); err != nil || !got.IsDefault {
		t.Fatalf("switch = %+v, %v; want the second script as the default", got, err)
	}
	if got, err := e.store.Get(e.admin, first.ID); err != nil || got.IsDefault {
		t.Fatalf("first = %+v, %v; want it not the default", got, err)
	}
	if got, err := e.store.UnsetDefault(e.admin, first.ID); err != nil || got.IsDefault {
		t.Fatalf("unset of a script that is not the default = %+v, %v; want it as it is", got, err)
	}
	if got, err := e.store.Get(e.admin, second.ID); err != nil || !got.IsDefault {
		t.Fatalf("second = %+v, %v; want it still the default", got, err)
	}
	if _, err := e.store.Purge(e.admin, second.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of the default = %v, want Conflict", err)
	}
	if _, err := e.store.UnsetDefault(e.admin, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, second.ID); err != nil {
		t.Fatalf("purge after the unset: %v", err)
	}
}

func TestAnotherUsersScriptIsDenied(t *testing.T) {
	e := newEnv(t)
	s := e.create(t, "secret")
	if _, err := e.store.Get(e.other, s.ID); err == nil {
		t.Fatal("a user with no role read the script of another user")
	}
	if _, err := e.store.SearchRevisions(e.other, s.ID, bootstrapscript.RevisionSearchInput{}); err == nil {
		t.Fatal("a user with no role read the revisions of the script of another user")
	}
	if _, err := e.store.ScopedSearch(e.other, []entity.UserID{e.user}, bootstrapscript.SearchInput{}); err == nil {
		t.Fatal("a user with no role searched the scripts of another user")
	}
	if _, err := e.store.AddRevision(e.other, s.ID, bootstrapscript.RevisionInput{Script: "x"}); err == nil {
		t.Fatal("a user with no role added a revision")
	}
	if _, err := e.store.Purge(e.other, s.ID); err == nil {
		t.Fatal("a user with no role purged the script of another user")
	}
	if _, err := e.store.Create(e.other, bootstrapscript.CreateInput{UserID: e.user, Script: "x"}); err == nil {
		t.Fatal("a user with no role created a script of another user")
	}
}

func TestScopedSearchFiltersTheDefault(t *testing.T) {
	e := newEnv(t)
	def, _ := e.create(t, "a"), e.create(t, "b")
	if _, err := e.store.SwitchDefault(e.admin, def.ID); err != nil {
		t.Fatal(err)
	}
	yes := true
	res, err := e.store.ScopedSearch(e.admin, []entity.UserID{e.user}, bootstrapscript.SearchInput{Filter: bootstrapscript.Filter{IsDefault: &yes}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != def.ID || !res.Items[0].IsDefault {
		t.Fatalf("default scripts = %+v, %v; want only the default", res.Items, err)
	}
	no := false
	res, err = e.store.ScopedSearch(e.admin, []entity.UserID{e.user}, bootstrapscript.SearchInput{Filter: bootstrapscript.Filter{IsDefault: &no}})
	if err != nil || len(res.Items) != 1 || res.Items[0].IsDefault {
		t.Fatalf("scripts that are not the default = %+v, %v; want one", res.Items, err)
	}
}

func TestAMissingIdAndAnotherUsersIdAnswerTheSame(t *testing.T) {
	e := newEnv(t)
	s := e.create(t, "a")
	missing := entity.NewFieldID[entity.BootstrapScriptKind](uuid.Must(uuid.NewV7()))
	for name, id := range map[string]entity.BootstrapScriptID{"missing": missing, "another user's": s.ID} {
		if _, err := e.store.Get(e.other, id); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("get of the %s id = %v, want invalid input", name, err)
		}
		if _, err := e.store.SearchRevisions(e.other, id, bootstrapscript.RevisionSearchInput{}); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("revisions of the %s id = %v, want invalid input", name, err)
		}
	}
}

func TestTheOwnerWithNoSystemRoleCreatesAndReadsTheScript(t *testing.T) {
	e := newEnv(t)
	e.grantUser(t, rbac.PermissionRead, rbac.PermissionUpdate)
	owner := ctxOf(e.user, rbac.User)
	s, err := e.store.Create(owner, bootstrapscript.CreateInput{UserID: e.user, Script: "echo a"})
	if err != nil {
		t.Fatalf("create by the owner: %v", err)
	}
	got, err := e.store.Get(owner, s.ID)
	if err != nil || got.ID != s.ID {
		t.Fatalf("get by the owner = %+v, %v; want the script", got, err)
	}
	res, err := e.store.BulkGetRevisions(owner, []entity.BootstrapScriptRevisionID{s.LatestRevisionID})
	if err != nil || len(res.Successes) != 1 || res.Successes[0].Script != "echo a" {
		t.Fatalf("latest revision by the owner = %+v, %v; want the first revision", res, err)
	}
	res, err = e.store.BulkGetRevisions(e.other, []entity.BootstrapScriptRevisionID{s.LatestRevisionID})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
		t.Fatalf("revisions by another user = %+v, %v; want the revision in Failed", res, err)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	e.create(t, "a")
	spec, orders := bootstrapscriptstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	revSpec, revOrders := bootstrapscriptstore.RevisionSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, revSpec, revOrders)
}
