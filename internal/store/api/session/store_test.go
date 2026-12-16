package sessionstore_test

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// waker counts the wake-ups of the session reconciler.
type waker struct {
	mu sync.Mutex
	n  int
}

func (w *waker) Notify(t entity.Type) {
	if t != session.Type() {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.n++
}

func (w *waker) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

type env struct {
	*sessiontest.Env
	store  *sessionstore.Store
	wake   *waker
	admin  context.Context
	global entity.RuntimeID
}

func userCtx(role rbac.SystemRole) (context.Context, entity.UserID) {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	w := &waker{}
	store, err := sessionstore.New(sessionstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Graph: graph.New(),
		History: history.New(), Positions: writepos.New(), Wakeup: w,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := userCtx(rbac.Superadmin)
	return &env{Env: sessiontest.New(t, pool), store: store, wake: w, admin: admin, global: gate.GlobalID()}
}

func (e *env) historyRows(t *testing.T, id uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM transition_history WHERE target_id = $1 AND to_state IN ('stopped', 'running')`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) set(t *testing.T, id uuid.UUID, sql string) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), sql, id); err != nil {
		t.Fatal(err)
	}
}

func firstPage() query.Page {
	limit := 10
	return query.Page{Limit: &limit}
}

func sid(id uuid.UUID) entity.SessionID { return entity.NewID[entity.SessionKind](id) }

func wantKind(t *testing.T, err error, want errcode.Kind) {
	t.Helper()
	if got, _ := errcode.KindOf(err); got != want {
		t.Fatalf("error = %v, want kind %s", err, want)
	}
}

// A stop writes desired_state stopped, records the change and wakes the worker once. The same
// request again writes nothing: no history row and no wake-up.
func TestStopRecordsTheChangeAndRepeatingItChangesNothing(t *testing.T) {
	e := newEnv(t)
	id, _ := e.AddSession(e.GroupA, "stop")
	e.set(t, id, `UPDATE sessions SET state = 'running' WHERE id = $1`)
	got, err := e.store.Stop(e.admin, sid(id))
	if err != nil || got.DesiredState != session.DesiredStopped {
		t.Fatalf("stop = %+v, %v, want desired_state stopped", got, err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
	if _, err := e.store.Stop(e.admin, sid(id)); err != nil {
		t.Fatalf("the second stop: %v", err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("after the second stop: history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
}

// A start of a stopped session writes desired_state running; a start of a session that runs
// already changes nothing.
func TestStartRecordsTheChangeAndRepeatingItChangesNothing(t *testing.T) {
	e := newEnv(t)
	id, _ := e.AddSession(e.GroupA, "start")
	e.set(t, id, `UPDATE sessions SET state = 'stopped', desired_state = 'stopped' WHERE id = $1`)
	got, err := e.store.Start(e.admin, sid(id))
	if err != nil || got.DesiredState != session.DesiredRunning {
		t.Fatalf("start = %+v, %v, want desired_state running", got, err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
	if _, err := e.store.Start(e.admin, sid(id)); err != nil {
		t.Fatalf("the second start: %v", err)
	}
	if n, w := e.historyRows(t, id), e.wake.count(); n != 1 || w != 1 {
		t.Fatalf("after the second start: history rows = %d, wake-ups = %d, want 1 and 1", n, w)
	}
}

// A session that is ending is a conflict, a session that is not interactive is invalid input, and
// a start of a session that is not stopping or stopped is a conflict. None writes or wakes.
func TestStopAndStartRefuseWhatTheyCannotChange(t *testing.T) {
	e := newEnv(t)
	ending, _ := e.AddSession(e.GroupA, "ending")
	e.set(t, ending, `UPDATE sessions SET state = 'terminating', desired_state = 'terminated' WHERE id = $1`)
	_, err := e.store.Stop(e.admin, sid(ending))
	wantKind(t, err, errcode.Conflict)
	_, err = e.store.Start(e.admin, sid(ending))
	wantKind(t, err, errcode.Conflict)

	batch, _ := e.AddSession(e.GroupA, "batch")
	e.set(t, batch, `UPDATE sessions SET session_type = 'batch' WHERE id = $1`)
	_, err = e.store.Stop(e.admin, sid(batch))
	wantKind(t, err, errcode.InvalidInput)

	pending, _ := e.AddSession(e.GroupA, "pending")
	e.set(t, pending, `UPDATE sessions SET desired_state = 'stopped' WHERE id = $1`)
	_, err = e.store.Start(e.admin, sid(pending))
	wantKind(t, err, errcode.Conflict)
	if e.wake.count() != 0 {
		t.Errorf("wake-ups = %d, want none", e.wake.count())
	}
}

// scope makes a project node in the permission graph, and member returns a user with a role of it
// that holds READ on the sessions.
func (e *env) member(t *testing.T, project uuid.UUID) context.Context {
	t.Helper()
	ctx := t.Context()
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(ctx, tx, entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: project}, []entity.RuntimeID{e.global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := e.Pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('member-' || $1::text, 'custom', 'ready', 'project', $1) RETURNING id`, project).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(session.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	uctx, user := userCtx(rbac.User)
	if _, err := e.Pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	return uctx
}

// The sessions of a domain are those of its projects: a domain with a project finds the session
// of the project, a domain with no project finds none.
func TestDomainScopeSearchReadsTheProjectsOfTheDomain(t *testing.T) {
	e := newEnv(t)
	id, _ := e.AddSession(e.GroupA, "in-domain")
	domainScope := session.DomainScope(entity.NewID[entity.DomainKind](e.Domain))
	res, err := e.store.ScopedSearch(e.admin, []session.Scope{domainScope}, session.SearchInput{Page: firstPage()})
	if err != nil || res.Total != 1 || res.Items[0].ID.UUID() != id {
		t.Fatalf("search = %+v, %v, want the session of the project", res, err)
	}
	empty := session.DomainScope(entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
	res, err = e.store.ScopedSearch(e.admin, []session.Scope{empty}, session.SearchInput{Page: firstPage()})
	if err != nil || res.Total != 0 || len(res.Items) != 0 {
		t.Fatalf("search of a domain with no project = %+v, %v, want an empty result", res, err)
	}
}

// Each scope of a scoped aggregate is answered on its own: the scope the caller reads has its
// count, and the one it does not has the error in Err.
func TestScopedAggregatesAnswerEachScopeOnItsOwn(t *testing.T) {
	e := newEnv(t)
	e.AddSession(e.GroupA, "counted")
	user := e.member(t, e.Project)
	other := session.ProjectScope(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())))
	own := session.ProjectScope(entity.NewID[entity.ProjectKind](e.Project))
	got, err := e.store.ScopedAggregates(user, session.ScopedAggregateInput{Scopes: []session.Scope{own, other}})
	if err != nil || len(got) != 2 {
		t.Fatalf("aggregates = %+v, %v, want two entries", got, err)
	}
	if got[0].Err != nil || got[0].Result.Total.Count != 1 {
		t.Errorf("own scope = %+v, want a count of 1", got[0])
	}
	if got[1].Err == nil {
		t.Errorf("a scope the caller does not read = %+v, want an error", got[1])
	}
}
