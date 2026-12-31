package errorlogstore_test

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
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	errorlogstore "github.com/lablup/backend.ai/internal/store/api/errorlog"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type dropAudit struct{ entries *[]audit.Entry }

func (d dropAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	if d.entries != nil {
		*d.entries = append(*d.entries, e)
	}
	return nil
}

func TestScopedSearchLeavesOutClearedLogsByDefault(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-user")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	kept, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	cleared, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE error_logs SET is_cleared = true WHERE id = $1`, cleared.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	res, err := s.ScopedSearch(ctx, errorlog.ScopedSearchInput{UserID: user})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != kept.ID {
		t.Fatalf("ScopedSearch = %+v, want only the log that is not cleared", res.Items)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-index")
	ctx := actorCtx(user, rbac.Superadmin)
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	spec, orders := errorlogstore.SpecOf(s)
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// exec runs a statement of the test setup.
func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// readOf is READ on the subject type, held in the scope.
type readOf struct {
	scope   entity.RuntimeID
	subject entity.Type
}

// grant gives the user a role of the scope of r that holds READ on its subject type.
func grant(t *testing.T, pool *pgxpool.Pool, user entity.UserID, r readOf) {
	t.Helper()
	var role uuid.UUID
	err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(r.scope.Type), r.scope.UUID).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(r.subject), int16(rbac.PermissionRead))
	exec(t, pool, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role)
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

func actorCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	u := requestctx.ActorUser{ID: id, Role: role}
	ctx := requestctx.WithRequestID(context.Background(), "request-3")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestScopedSearchAsksTheGateAboutTheOwner(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	owner := insertUser(t, pool, "error-log-gate-owner")
	other := insertUser(t, pool, "error-log-gate-other")
	withGlobal := insertUser(t, pool, "error-log-gate-global")
	addNode(t, pool, owner)
	addNode(t, pool, other)
	addNode(t, pool, withGlobal)
	grant(t, pool, owner, readOf{scope: owner.Runtime(), subject: entity.UserKind{}.Type()})
	grant(t, pool, withGlobal, readOf{scope: singletons.Global, subject: errorlog.Type()})

	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	created, err := s.Create(actorCtx(owner, rbac.Superadmin), in)
	if err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context) (query.Result[errorlog.ErrorLog], error) {
		return s.ScopedSearch(ctx, errorlog.ScopedSearchInput{UserID: owner})
	}

	t.Run("the owner reads its own logs", func(t *testing.T) {
		res, err := read(actorCtx(owner, rbac.User))
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != created.ID {
			t.Fatalf("read = %+v, %v; want the log of the owner", res.Items, err)
		}
	})
	t.Run("another user is refused", func(t *testing.T) {
		_, err := read(actorCtx(other, rbac.User))
		var ec *errcode.Error
		if !errors.As(err, &ec) || ec.Code() != "user_search_bad-request" {
			t.Fatalf("read = %v, want the code user_search_bad-request", err)
		}
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Fatalf("kind = %v, want InvalidInput", kind)
		}
	})
	t.Run("the global read of the error logs reads any user", func(t *testing.T) {
		res, err := read(actorCtx(withGlobal, rbac.User))
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != created.ID {
			t.Fatalf("read = %+v, %v; want the log of the owner", res.Items, err)
		}
	})

	bulk := func(ctx context.Context) query.Partial[entity.ErrorLogID, errorlog.ErrorLog] {
		missing := entity.NewFieldID[entity.ErrorLogKind](uuid.Must(uuid.NewV7()))
		res, err := s.BulkGet(ctx, []entity.ErrorLogID{created.ID, missing})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	t.Run("the owner gets its own log by id", func(t *testing.T) {
		res := bulk(actorCtx(owner, rbac.User))
		if len(res.Successes) != 1 || res.Successes[0].ID != created.ID || len(res.Failed) != 1 {
			t.Fatalf("BulkGet = %+v, want the log of the owner and the miss failed", res)
		}
	})
	t.Run("another user does not get the log by id", func(t *testing.T) {
		res := bulk(actorCtx(other, rbac.User))
		if len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("BulkGet = %+v, want both ids failed", res)
		}
	})
	t.Run("a superadmin gets the log by id", func(t *testing.T) {
		res := bulk(actorCtx(other, rbac.Superadmin))
		if len(res.Successes) != 1 || res.Successes[0].ID != created.ID {
			t.Fatalf("BulkGet = %+v, want the log", res)
		}
	})
}

func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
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

func TestCreateRecordsTheOwnerOnce(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	var entries []audit.Entry
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{entries: &entries}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-audit")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-2")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	if _, err := s.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries[0].Targets) != 1 {
		t.Fatalf("audit entries = %+v, want one entry with the owner once", entries)
	}
}

func TestSearchByAnEmptyRequestStatusFilterIsInvalidInput(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-empty-filter")
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx := requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
	in := errorlog.SearchInput{Filter: errorlog.Filter{RequestStatus: &query.IntFilter{}}}
	_, err = s.GlobalSearch(ctx, in)
	if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
		t.Fatalf("GlobalSearch with requestStatus: {} = %v, want InvalidInput", err)
	}
}

type superEnv struct {
	store *errorlogstore.Store
	pool  *pgxpool.Pool
	ctx   context.Context
}

func newSuperStore(t *testing.T) (*errorlogstore.Store, context.Context) {
	e := newSuperEnv(t)
	return e.store, e.ctx
}

func newSuperEnv(t *testing.T) superEnv {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := errorlogstore.New(errorlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	user := insertUser(t, pool, "error-log-update")
	return superEnv{store: s, pool: pool, ctx: actorCtx(user, rbac.Superadmin)}
}

func TestGetAndUpdateTheClearedFlag(t *testing.T) {
	s, ctx := newSuperStore(t)
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	created, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, created.ID)
	if err != nil || got.IsCleared {
		t.Fatalf("Get = %+v, %v; want a log that is not cleared", got, err)
	}
	up, err := s.Update(ctx, created.ID, errorlog.UpdateInput{IsCleared: true})
	if err != nil || !up.IsCleared {
		t.Fatalf("Update = %+v, %v; want a cleared log", up, err)
	}
	if _, err := s.Get(ctx, entity.NewFieldID[entity.ErrorLogKind](uuid.Must(uuid.NewV7()))); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get of a missing log = %v, want NotFound", err)
	}
}

func TestPartialBulkUpdateAnswersEachItem(t *testing.T) {
	s, ctx := newSuperStore(t)
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	a, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewFieldID[entity.ErrorLogKind](uuid.Must(uuid.NewV7()))
	res, err := s.PartialBulkUpdate(ctx, []errorlog.BulkUpdateItem{
		{ID: a.ID, Input: errorlog.UpdateInput{IsCleared: true}},
		{ID: missing, Input: errorlog.UpdateInput{IsCleared: true}},
	})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || !res.Successes[0].IsCleared {
		t.Fatalf("PartialBulkUpdate = %+v, %v; want one cleared and one failed", res, err)
	}
	if _, err := s.PartialBulkUpdate(ctx, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("PartialBulkUpdate with no item = %v, want InvalidInput", err)
	}
}

// ownerless makes a log and clears its owner.
func (e superEnv) ownerless(t *testing.T) errorlog.ErrorLog {
	t.Helper()
	in := errorlog.CreateInput{Severity: errorlog.SeverityError, Source: "webui", Message: "m", ContextLang: "en", ContextEnv: []byte(`{}`)}
	created, err := e.store.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, e.pool, `UPDATE error_logs SET user_id = NULL WHERE id = $1`, created.ID.UUID())
	return created
}

// A log with no owner is read by a superadmin and a monitor, and another user gets InvalidInput.
func TestGetOfALogWithNoOwner(t *testing.T) {
	e := newSuperEnv(t)
	log := e.ownerless(t)
	if got, err := e.store.Get(e.ctx, log.ID); err != nil || got.ID != log.ID {
		t.Fatalf("Get by a superadmin = %+v, %v; want the log", got, err)
	}
	monitor := insertUser(t, e.pool, "error-log-ownerless-monitor")
	if got, err := e.store.Get(actorCtx(monitor, rbac.Monitor), log.ID); err != nil || got.ID != log.ID {
		t.Fatalf("Get by a monitor = %+v, %v; want the log", got, err)
	}
	other := insertUser(t, e.pool, "error-log-ownerless-reader")
	if _, err := e.store.Get(actorCtx(other, rbac.User), log.ID); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Get by a user = %v, want InvalidInput", err)
	}
}

// A log with no owner is updated by a superadmin only, by Update and by PartialBulkUpdate alike.
func TestUpdateOfALogWithNoOwner(t *testing.T) {
	e := newSuperEnv(t)
	monitor := insertUser(t, e.pool, "error-log-ownerless-writer-monitor")
	other := insertUser(t, e.pool, "error-log-ownerless-writer")
	cleared := errorlog.UpdateInput{IsCleared: true}

	log := e.ownerless(t)
	for name, ctx := range map[string]context.Context{"monitor": actorCtx(monitor, rbac.Monitor), "user": actorCtx(other, rbac.User)} {
		if _, err := e.store.Update(ctx, log.ID, cleared); err == nil {
			t.Fatalf("Update by a %s succeeded", name)
		}
		res, err := e.store.PartialBulkUpdate(ctx, []errorlog.BulkUpdateItem{{ID: log.ID, Input: cleared}})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 || res.Failed[0].ID != log.ID {
			t.Fatalf("PartialBulkUpdate by a %s = %+v, %v; want the log in Failed", name, res, err)
		}
	}
	if got, err := e.store.Update(e.ctx, log.ID, cleared); err != nil || !got.IsCleared {
		t.Fatalf("Update by a superadmin = %+v, %v; want a cleared log", got, err)
	}
	second := e.ownerless(t)
	res, err := e.store.PartialBulkUpdate(e.ctx, []errorlog.BulkUpdateItem{{ID: second.ID, Input: cleared}})
	if err != nil || len(res.Successes) != 1 || !res.Successes[0].IsCleared {
		t.Fatalf("PartialBulkUpdate by a superadmin = %+v, %v; want a cleared log", res, err)
	}
}
