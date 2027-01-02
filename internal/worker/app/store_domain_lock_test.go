package app_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessiontemplatestore "github.com/lablup/backend.ai/internal/store/api/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdomain "github.com/lablup/backend.ai/internal/store/worker/domain"
)

type storeDomainEnv struct {
	api   *domainstoretest.Env
	store *workerdomain.Store
	// ctx is a context of the worker, the actor of its records.
	ctx context.Context
}

func newStoreDomainEnv(t *testing.T) storeDomainEnv {
	t.Helper()
	pool := migrationtest.New(t)
	s, err := workerdomain.New(pool, storeNotifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	return storeDomainEnv{api: domainstoretest.New(t, pool), store: s, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor())}
}

// requested makes a soft deleted domain whose purge is requested. seed makes the domain, with
// no child: a domain create through the store makes a model-store project.
func (e storeDomainEnv) requested(t *testing.T, name string) domain.Domain {
	t.Helper()
	id := seed.NewDomain(t, e.api.Pool, seed.Domain{Name: name})
	d, err := e.api.Store.SoftDelete(e.api.Admin, id)
	if err != nil {
		t.Fatalf("soft delete %s: %v", name, err)
	}
	if _, err := e.api.Store.Purge(e.api.Admin, d.ID); err != nil {
		t.Fatalf("purge %s: %v", name, err)
	}
	return d
}

// purging makes a domain whose purge began.
func (e storeDomainEnv) purging(t *testing.T, name string) domain.Domain {
	t.Helper()
	d := e.requested(t, name)
	if moved, err := e.store.BeginPurge(e.ctx, []entity.DomainID{d.ID}); err != nil || len(moved) != 1 {
		t.Fatalf("begin the purge of %s = %v, %v", name, moved, err)
	}
	return d
}

// storeNotifier returns a wake-up notifier that sends every 10ms until the test ends.
func storeNotifier(t *testing.T, pool *pgxpool.Pool) *wakeup.Notifier {
	t.Helper()
	n, err := wakeup.New(pool, wakeup.Options{Interval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = n.Run(t.Context())
	}()
	t.Cleanup(func() { <-done })
	return n
}

// storeDeadlocks counts the statements that end in a deadlock. The write pipeline runs such a
// write again, so the result of a request does not show one.
type storeDeadlocks struct{ n atomic.Int32 }

func (*storeDeadlocks) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (d *storeDeadlocks) TraceQueryEnd(_ context.Context, _ *pgx.Conn, end pgx.TraceQueryEndData) {
	var pgErr *pgconn.PgError
	if errors.As(end.Err, &pgErr) && pgErr.Code == "40P01" {
		d.n.Add(1)
	}
}

// waitingFor waits until n statements wait for a lock or done has a result.
func (e storeDomainEnv) waitingFor(ctx context.Context, t *testing.T, n int, done <-chan error) {
	t.Helper()
	require.Eventually(t, func() bool {
		var got int
		err := e.api.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got)
		return err == nil && (got == n || len(done) > 0)
	}, 10*time.Second, 20*time.Millisecond)
}

// storeDomainRace is a purging domain with a user and a project that a session template request names,
// while the purge is not yet requested on them.
type storeDomainRace struct {
	storeDomainEnv
	ctx       context.Context
	stop      context.CancelFunc
	admin     context.Context
	domainID  entity.DomainID
	user      entity.UserID
	found     *storeDeadlocks
	children  *workerdomain.Store
	templates *sessiontemplatestore.Store
	input     sessiontemplate.CreateInput
}

func newStoreDomainRace(t *testing.T) *storeDomainRace {
	t.Helper()
	e := newStoreDomainEnv(t)
	d := e.purging(t, "raced")
	project := seed.NewProject(t, e.api.Pool, seed.Project{Domain: d.ID})
	user := seed.NewUser(t, e.api.Pool, seed.User{Domain: d.ID})
	r := &storeDomainRace{storeDomainEnv: e, admin: domainstoretest.UserContext(rbac.Superadmin), domainID: d.ID, user: user}
	r.ctx, r.stop = context.WithTimeout(e.ctx, 30*time.Second)
	t.Cleanup(r.stop)

	found := &storeDeadlocks{}
	config := e.api.Pool.Config()
	config.ConnConfig.Tracer = found
	traced, err := pgxpool.NewWithConfig(r.ctx, config)
	require.NoError(t, err)
	t.Cleanup(traced.Close)
	children, err := workerdomain.New(traced, storeNotifier(t, e.api.Pool))
	require.NoError(t, err)
	singletons, err := rbacstore.LoadSingletons(r.ctx, traced)
	require.NoError(t, err)
	templates, err := sessiontemplatestore.New(sessiontemplatestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(traced, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: storeDropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   storeNotifier(t, e.api.Pool),
	})
	require.NoError(t, err)
	r.found, r.children, r.templates = found, children, templates
	r.input = sessiontemplate.CreateInput{
		Name: "raced", UserID: &user, ProjectID: &project,
		SessionType: sessiontemplate.SessionBatch, ClusterMode: sessiontemplate.ClusterSingleNode,
		KernelGroups: []sessiontemplate.KernelGroup{{Role: "main", ReplicaCount: 1}},
	}
	return r
}

// overlap runs the request while the purge request of the domain waits for the user, and
// checks that both end with no deadlock.
func (r *storeDomainRace) overlap(t *testing.T, request func() error) {
	t.Helper()
	// The purge request waits for the user after it wrote what it writes before the users.
	blocker, err := r.api.Pool.Begin(r.ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Rollback(context.WithoutCancel(r.ctx)) }()
	_, err = blocker.Exec(r.ctx, `SELECT id FROM users WHERE id = $1 FOR SHARE`, r.user)
	require.NoError(t, err)
	requested := make(chan error, 1)
	go func() {
		_, err := r.children.RequestChildren(r.ctx, []entity.DomainID{r.domainID})
		requested <- err
	}()
	r.waitingFor(r.ctx, t, 1, requested)
	done := make(chan error, 1)
	go func() { done <- request() }()
	r.waitingFor(r.ctx, t, 2, done)
	require.NoError(t, blocker.Commit(r.ctx))

	for _, result := range []<-chan error{requested, done} {
		select {
		case err := <-result:
			require.NoError(t, err)
		case <-r.ctx.Done():
			t.Fatal("a request did not end")
		}
	}
	require.Zero(t, r.found.n.Load(), "the purge request and the session template request deadlocked")
}

// The create holds the domain before the user and the project, so that it waits for the purge
// request of the domain with no row the request writes.
func TestRequestChildrenAndASessionTemplateCreateTakeTurns(t *testing.T) {
	t.Parallel()
	r := newStoreDomainRace(t)
	r.overlap(t, func() error {
		_, err := r.templates.Create(r.admin, r.input)
		return err
	})
}

// The purge request of a domain writes its users before its projects, as the restore of a
// session template locks them.
func TestRequestChildrenAndASessionTemplateRestoreTakeTurns(t *testing.T) {
	t.Parallel()
	r := newStoreDomainRace(t)
	made, err := r.templates.Create(r.admin, r.input)
	require.NoError(t, err)
	_, err = r.templates.SoftDelete(r.admin, made.ID)
	require.NoError(t, err)
	r.overlap(t, func() error {
		_, err := r.templates.Restore(r.admin, made.ID)
		return err
	})
}
