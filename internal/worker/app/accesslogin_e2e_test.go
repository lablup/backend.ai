package app_test

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/reconcile"
	workeraccesslogin "github.com/lablup/backend.ai/internal/store/worker/accesslogin"
	accessloginjob "github.com/lablup/backend.ai/internal/worker/periodic/accesslogin"
)

// jobClock is months away from the clock of the database, so a deletion that used the latter
// would not give the expected rows.
type jobClock struct {
	reconcile.SystemClock
	ahead time.Duration
}

func (c jobClock) Now() time.Time { return time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC).Add(c.ahead) }

// accessLoginEnv holds access logins without the rows they refer to other than login sessions.
type accessLoginEnv struct {
	t     *testing.T
	pool  *pgxpool.Pool
	store *workeraccesslogin.Store
	rows  int

	mu      sync.Mutex
	deleted int
}

func newAccessLoginEnv(t *testing.T) *accessLoginEnv {
	t.Helper()
	pool := migrationtest.New(t)
	store, err := workeraccesslogin.New(pool)
	require.NoError(t, err)
	return &accessLoginEnv{t: t, pool: pool, store: store}
}

// The store of the job, counting what each call deleted.
func (e *accessLoginEnv) DeleteExpiredCodes(ctx context.Context, expiredBy time.Time, limit int) (int, error) {
	n, err := e.store.DeleteExpiredCodes(ctx, expiredBy, limit)
	e.count(n)
	return n, err
}

func (e *accessLoginEnv) SweepEndedSessionLogins(ctx context.Context, in ingressfrontend.LoginSweep) (ingressfrontend.SweptLogins, error) {
	got, err := e.store.SweepEndedSessionLogins(ctx, in)
	e.count(got.Deleted)
	return got, err
}

func (e *accessLoginEnv) count(n int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deleted += n
}

func (e *accessLoginEnv) job(batch int) *accessloginjob.Job {
	e.t.Helper()
	return e.jobAt(jobClock{}, batch)
}

// jobAt returns a job with the default grace of a minute.
func (e *accessLoginEnv) jobAt(clock jobClock, batch int) *accessloginjob.Job {
	e.t.Helper()
	job, err := accessloginjob.New(accessloginjob.Deps{Store: e, Clock: clock},
		accessloginjob.Options{Batch: batch, SessionIdleLimit: time.Hour})
	require.NoError(e.t, err)
	return job
}

// insert runs sql without the checks of the foreign keys.
func (e *accessLoginEnv) insert(sql string, args ...any) {
	e.t.Helper()
	require.NoError(e.t, pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(e.t.Context(), sql, args...)
		return err
	}))
}

type loginSessionRow struct {
	status   string
	expires  time.Duration
	lastUsed time.Duration
	// neverUsed leaves the session with no last use; lastUsed is then the time of its creation.
	neverUsed bool
}

// session inserts a login session whose times are relative to the clock of the job.
func (e *accessLoginEnv) session(r loginSessionRow) uuid.UUID {
	e.t.Helper()
	now := jobClock{}.Now()
	id := uuid.Must(uuid.NewV7())
	var invalidated *time.Time
	if r.status != "active" {
		invalidated = &now
	}
	created, lastAccessed := now.Add(-24*time.Hour), new(now.Add(r.lastUsed))
	if r.neverUsed {
		created, lastAccessed = now.Add(r.lastUsed), nil
	}
	e.insert(`INSERT INTO login_sessions (id, user_id, token_hash, status, invalidated_at, expires_at, created_at, last_accessed_at)
		VALUES ($1, $2, sha256($3::bytea), $4, $5, $6, $7, $8)`,
		id, uuid.Must(uuid.NewV7()), id[:], r.status, invalidated, now.Add(r.expires), created, lastAccessed)
	return id
}

func liveSession() loginSessionRow {
	return loginSessionRow{status: "active", expires: time.Hour, lastUsed: -time.Minute}
}

// code inserts a login with a code that expires at the offset from the clock of the job.
func (e *accessLoginEnv) code(name string, session uuid.UUID, expires time.Duration) {
	e.t.Helper()
	e.rows++
	e.insert(`INSERT INTO ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, code_hash, code_expires_at, state_hash, return_path)
		VALUES ($1, $2, $3, sha256($4::bytea), $5, sha256('state'), $6)`,
		uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), session, []byte("code"+strconv.Itoa(e.rows)), jobClock{}.Now().Add(expires), "/"+name)
}

// cookie inserts a login whose code became an app cookie.
func (e *accessLoginEnv) cookie(name string, session uuid.UUID) {
	e.t.Helper()
	e.rows++
	e.insert(`INSERT INTO ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, cookie_hash, state_hash, return_path)
		VALUES ($1, $2, $3, sha256($4::bytea), sha256('state'), $5)`,
		uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), session, []byte("cookie"+strconv.Itoa(e.rows)), "/"+name)
}

// left returns the names of the logins that are left.
func (e *accessLoginEnv) left() []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.t.Context(), `SELECT substr(return_path, 2) FROM ingress_access_logins ORDER BY return_path`)
	require.NoError(e.t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(e.t, err)
	return got
}

func TestAccessLoginsThatCanNoLongerBeUsedAreDeleted(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	live := e.session(liveSession())
	e.code("waiting code", live, time.Second)
	e.code("expired code", live, -time.Minute-time.Second)
	e.code("code at the end of the grace", live, -time.Minute)
	e.cookie("cookie", live)
	for name, session := range map[string]loginSessionRow{
		"revoked":     {status: "revoked", expires: time.Hour, lastUsed: -time.Minute},
		"invalidated": {status: "invalidated", expires: time.Hour, lastUsed: -time.Minute},
		"expired":     {status: "active", expires: -time.Minute, lastUsed: -time.Minute},
		"idle":        {status: "active", expires: time.Hour, lastUsed: -time.Hour - time.Minute},
	} {
		id := e.session(session)
		e.cookie("cookie of "+name, id)
		e.code("waiting code of "+name, id, time.Second)
	}
	e.cookie("cookie used within the idle limit", e.session(loginSessionRow{status: "active", expires: time.Second, lastUsed: -time.Hour + time.Second}))

	require.NoError(t, e.job(0).Once(workerContext(t)))
	require.Equal(t, []string{"cookie", "cookie used within the idle limit", "waiting code"}, e.left())
}

func TestAccessLoginDeletionWaitsForTheExpiryGrace(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	live := e.session(liveSession())
	e.code("expired code", live, -time.Second)
	e.cookie("expired session", e.session(loginSessionRow{status: "active", expires: -time.Second, lastUsed: -time.Minute}))
	e.cookie("idle session", e.session(loginSessionRow{status: "active", expires: time.Hour, lastUsed: -time.Hour - time.Second}))

	require.NoError(t, e.job(0).Once(workerContext(t)))
	require.Equal(t, []string{"expired code", "expired session", "idle session"}, e.left())

	require.NoError(t, e.jobAt(jobClock{ahead: time.Minute}, 0).Once(workerContext(t)))
	require.Empty(t, e.left())
}

// A session has no last use right after its login, and its creation counts as one.
func TestAccessLoginDeletionCountsTheCreationOfASessionNeverUsed(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	e.cookie("created within the idle limit", e.session(loginSessionRow{status: "active", expires: time.Hour, lastUsed: -time.Minute, neverUsed: true}))
	e.cookie("created before the idle limit", e.session(loginSessionRow{status: "active", expires: time.Hour, lastUsed: -2 * time.Hour, neverUsed: true}))

	require.NoError(t, e.job(0).Once(workerContext(t)))
	require.Equal(t, []string{"created within the idle limit"}, e.left())
}

func TestAccessLoginDeletionGoesOnBeyondOneBatch(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	live := e.session(liveSession())
	ended := e.session(loginSessionRow{status: "revoked", expires: time.Hour, lastUsed: -time.Minute})
	want := map[string]bool{}
	for i := range 7 {
		name := "kept " + strconv.Itoa(i)
		want[name] = true
		e.code("expired "+strconv.Itoa(i), live, -2*time.Minute)
		e.cookie(name, live)
		e.cookie("ended "+strconv.Itoa(i), ended)
	}

	require.NoError(t, e.job(2).Once(workerContext(t)))
	require.Equal(t, slices.Sorted(maps.Keys(want)), e.left())
	require.Equal(t, 14, e.deleted)
}

func TestTwoAccessLoginJobsDeleteEachLoginOnce(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	live := e.session(liveSession())
	ended := e.session(loginSessionRow{status: "revoked", expires: time.Hour, lastUsed: -time.Minute})
	for i := range 50 {
		e.code("expired "+strconv.Itoa(i), live, -2*time.Minute)
		e.cookie("ended "+strconv.Itoa(i), ended)
	}

	jobs := []*accessloginjob.Job{e.job(3), e.job(3)}
	errs := make(chan error, len(jobs))
	ctx := workerContext(t)
	for _, job := range jobs {
		go func() { errs <- job.Once(ctx) }()
	}
	for range jobs {
		require.NoError(t, <-errs)
	}
	// A pass may leave a row the other one held, which the next pass takes.
	require.NoError(t, e.job(3).Once(ctx))
	require.Empty(t, e.left())
	require.Equal(t, 100, e.deleted)
}

// An exchange holds the row of its code until it commits. The deletion does not wait for it, and
// the login that became an app cookie stays.
func TestAccessLoginDeletionLeavesACodeBeingExchanged(t *testing.T) {
	t.Parallel()
	e := newAccessLoginEnv(t)
	live := e.session(liveSession())
	e.code("exchanged", live, -2*time.Minute)
	e.code("expired", live, -2*time.Minute)
	e.cookie("held", e.session(loginSessionRow{status: "revoked", expires: time.Hour, lastUsed: -time.Minute}))

	ctx, cancel := context.WithTimeout(workerContext(t), 10*time.Second)
	defer cancel()
	tx, err := e.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `UPDATE ingress_access_logins SET code_hash = NULL, code_expires_at = NULL, cookie_hash = sha256('new') WHERE return_path = '/exchanged'`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `SELECT 1 FROM ingress_access_logins WHERE return_path = '/held' FOR UPDATE`)
	require.NoError(t, err)

	require.NoError(t, e.job(0).Once(ctx))
	require.Equal(t, []string{"exchanged", "held"}, e.left())

	require.NoError(t, tx.Commit(ctx))
	require.NoError(t, e.job(0).Once(ctx))
	require.Equal(t, []string{"exchanged"}, e.left())
}
