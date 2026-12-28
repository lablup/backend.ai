package workerdomain_test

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

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessiontemplatestore "github.com/lablup/backend.ai/internal/store/api/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	workerdomain "github.com/lablup/backend.ai/internal/store/worker/domain"
)

type dropRecord struct{}

func (dropRecord) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// deadlocks counts the statements that end in a deadlock. The write pipeline runs such a
// write again, so the result of a request does not show one.
type deadlocks struct{ n atomic.Int32 }

func (*deadlocks) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (d *deadlocks) TraceQueryEnd(_ context.Context, _ *pgx.Conn, end pgx.TraceQueryEndData) {
	var pgErr *pgconn.PgError
	if errors.As(end.Err, &pgErr) && pgErr.Code == "40P01" {
		d.n.Add(1)
	}
}

// waitingFor waits until n statements wait for a lock or done has a result.
func (e env) waitingFor(ctx context.Context, t *testing.T, n int, done <-chan error) {
	t.Helper()
	require.Eventually(t, func() bool {
		var got int
		err := e.api.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got)
		return err == nil && (got == n || len(done) > 0)
	}, 10*time.Second, 20*time.Millisecond)
}

// The purge request of a domain writes its users before its projects, as the restore of a
// session template locks them, so the two do not deadlock.
func TestRequestChildrenAndASessionTemplateRestoreTakeTurns(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "raced")
	domainID := d.ID
	project := seed.NewProject(t, e.api.Pool, seed.Project{Domain: domainID})
	user := seed.NewUser(t, e.api.Pool, seed.User{Domain: domainID})
	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()

	found := &deadlocks{}
	config := e.api.Pool.Config()
	config.ConnConfig.Tracer = found
	traced, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	defer traced.Close()
	children, err := workerdomain.New(traced, notifier(t, e.api.Pool))
	require.NoError(t, err)
	singletons, err := rbacstore.LoadSingletons(ctx, traced)
	require.NoError(t, err)
	templates, err := sessiontemplatestore.New(sessiontemplatestore.Deps{
		Pools: db.NewPools(traced, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: dropRecord{}, Graph: graph.New(), History: history.New(), Positions: writepos.New(),
		Wakeup: notifier(t, e.api.Pool),
	})
	require.NoError(t, err)
	admin := domainstoretest.UserContext(rbac.Superadmin)

	made, err := templates.Create(admin, sessiontemplate.CreateInput{
		Name: "raced", UserID: &user, ProjectID: &project,
		SessionType: sessiontemplate.SessionBatch, ClusterMode: sessiontemplate.ClusterSingleNode,
		KernelGroups: []sessiontemplate.KernelGroup{{Role: "main", ReplicaCount: 1}},
	})
	require.NoError(t, err)
	_, err = templates.SoftDelete(admin, made.ID)
	require.NoError(t, err)

	// The purge request waits for the user after it wrote what it writes before the users.
	blocker, err := e.api.Pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Rollback(context.WithoutCancel(ctx)) }()
	_, err = blocker.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR SHARE`, user)
	require.NoError(t, err)
	requested := make(chan error, 1)
	go func() {
		_, err := children.RequestChildren(ctx, []entity.DomainID{domainID})
		requested <- err
	}()
	e.waitingFor(ctx, t, 1, requested)
	restored := make(chan error, 1)
	go func() {
		_, err := templates.Restore(admin, made.ID)
		restored <- err
	}()
	e.waitingFor(ctx, t, 2, restored)
	require.NoError(t, blocker.Commit(ctx))

	for _, done := range []<-chan error{requested, restored} {
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal("a request did not end")
		}
	}
	require.Zero(t, found.n.Load(), "the purge request and the restore deadlocked")
}
