package app_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerretention "github.com/lablup/backend.ai/internal/store/worker/retention"
	retentionjob "github.com/lablup/backend.ai/internal/worker/retention"
)

func retentionJob(t *testing.T, pool *pgxpool.Pool) *retentionjob.Job {
	t.Helper()
	store, err := workerretention.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	j, err := retentionjob.New(store, retentionjob.Options{}, reconcile.SystemClock{})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func execSQL(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// policySpec is a retention policy row.
type policySpec struct {
	category string
	days     int
	enabled  bool
}

func setPolicy(t *testing.T, pool *pgxpool.Pool, p policySpec) {
	t.Helper()
	execSQL(t, pool, `INSERT INTO retention_policies (category, retention_period, enabled) VALUES ($1, make_interval(days => $2), $3)
		ON CONFLICT ON CONSTRAINT uq_retention_policies_category DO UPDATE SET retention_period = EXCLUDED.retention_period, enabled = EXCLUDED.enabled, last_swept_at = NULL`,
		p.category, p.days, p.enabled)
}

// addSession makes a session in the state, ended days ago when it is terminated or cancelled,
// with a kernel group and a kernel. The foreign keys are off while it is inserted.
func addSession(t *testing.T, pool *pgxpool.Pool, state string, endedDaysAgo int) uuid.UUID {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`SET session_replication_role = replica`)
	defer exec(`RESET session_replication_role`)
	id, group, kernel, ref := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	finished := state == "terminated" || state == "cancelled"
	exec(`INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, terminated_at)
		VALUES ($1::uuid, $1::uuid::text, 'interactive', 0, 0, 1, $2, $2, $3, 'strict', '{}', 'running', now(), now(),
			CASE WHEN $4 THEN now() - make_interval(days => $5) END)`, id, ref, state, finished, endedDaysAgo)
	exec(`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, group, id)
	exec(`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, terminated_at)
		VALUES ($1, $2, $3, 1, 0, 'main1', $4, now(), now(), CASE WHEN $5 THEN now() - make_interval(days => $6) END)`,
		kernel, id, group, map[bool]string{true: "terminated", false: "running"}[finished], finished, endedDaysAgo)
	return id
}

// addUser makes a ready user in a new domain, which the foreign key of login_history needs.
func addUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	execSQL(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ($1::text, 'ready') RETURNING id),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text || '@example.com', d.id, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM d, rp, sp
		RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func sessionExists(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// Past the retention period the finished sessions and their kernels are deleted; a finished
// session within the period and a running one stay, however old.
func TestSessionsPastTheRetentionAreDeleted(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	setPolicy(t, pool, policySpec{"sessions", 30, true})
	terminatedOld := addSession(t, pool, "terminated", 60)
	cancelledOld := addSession(t, pool, "cancelled", 45)
	terminatedRecent := addSession(t, pool, "terminated", 1)
	runningOld := addSession(t, pool, "running", 0)
	execSQL(t, pool, `UPDATE sessions SET created_at = now() - interval '90 days' WHERE id = $1`, runningOld)
	// The ingress of a session holds back its node.
	execSQL(t, pool, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('session', $1)`, terminatedOld)
	execSQL(t, pool, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id, entity_type, entity_id),
		b AS (INSERT INTO ingress_backends (entity_type, entity_id, app_name, ingress_id) SELECT entity_type, entity_id, 'jupyter', id FROM i)
		INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'ingress', id FROM i`, terminatedOld)

	if err := retentionJob(t, pool).Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		id   uuid.UUID
		want bool
	}{"terminated old": {terminatedOld, false}, "cancelled old": {cancelledOld, false}, "terminated recent": {terminatedRecent, true}, "running old": {runningOld, true}} {
		if got := sessionExists(t, pool, tt.id); got != tt.want {
			t.Errorf("%s: exists = %v, want %v", name, got, tt.want)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM kernels WHERE session_id = ANY($1)`, []uuid.UUID{terminatedOld, cancelledOld}); n != 0 {
		t.Errorf("kernels of the deleted sessions = %d, want 0", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM kernels WHERE session_id = ANY($1)`, []uuid.UUID{terminatedRecent, runningOld}); n != 2 {
		t.Errorf("kernels of the kept sessions = %d, want 2", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM retention_policies WHERE category = 'sessions' AND last_swept_at IS NOT NULL`); n != 1 {
		t.Errorf("swept policies = %d, want 1", n)
	}
	if n := count(t, pool, `SELECT (SELECT count(*) FROM ingresses) + (SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress')`); n != 0 {
		t.Errorf("rows of the ingress of a deleted session = %d, want 0", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM transition_history WHERE target_type = 'ingress'
		AND from_state = 'purging' AND to_state = 'purged'`); n != 1 {
		t.Errorf("completed purges of the ingress = %d, want 1", n)
	}
}

// A finished session that a pending or stopped session depends on is kept past the retention
// period, with the dependency, so that the waiting session does not start. One that only a finished
// session depends on is deleted.
func TestSessionsOthersWaitForAreKept(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	setPolicy(t, pool, policySpec{"sessions", 30, true})
	dependOn := func(session, dependsOn uuid.UUID) {
		t.Helper()
		execSQL(t, pool, `INSERT INTO session_dependencies (session_id, depends_on) VALUES ($1, $2)`, session, dependsOn)
	}
	awaitedByPending := addSession(t, pool, "terminated", 60)
	awaitedByStopped := addSession(t, pool, "terminated", 60)
	awaitedByCancelled := addSession(t, pool, "terminated", 60)
	pending := addSession(t, pool, "pending", 0)
	stopped := addSession(t, pool, "stopped", 0)
	cancelled := addSession(t, pool, "cancelled", 1)
	execSQL(t, pool, `UPDATE sessions SET result = 'failure' WHERE id = ANY($1)`, []uuid.UUID{awaitedByPending, awaitedByStopped, awaitedByCancelled})
	dependOn(pending, awaitedByPending)
	dependOn(stopped, awaitedByStopped)
	dependOn(cancelled, awaitedByCancelled)

	if err := retentionJob(t, pool).Once(workerContext(t)); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		id   uuid.UUID
		want bool
	}{"awaited by pending": {awaitedByPending, true}, "awaited by stopped": {awaitedByStopped, true}, "awaited by cancelled": {awaitedByCancelled, false}} {
		if got := sessionExists(t, pool, tt.id); got != tt.want {
			t.Errorf("%s: exists = %v, want %v", name, got, tt.want)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM session_dependencies WHERE session_id = ANY($1)`, []uuid.UUID{pending, stopped}); n != 2 {
		t.Errorf("dependencies of the waiting sessions = %d, want 2", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM retention_policies WHERE category = 'sessions' AND last_swept_at IS NOT NULL`); n != 1 {
		t.Errorf("swept policies = %d, want 1", n)
	}
}

// A disabled policy deletes nothing of its category and is not recorded as swept; an enabled
// one deletes the old rows of its category and keeps the new ones.
func TestDisabledPolicyKeepsItsRows(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	user := addUser(t, pool)
	for _, age := range []string{"90 days", "1 day"} {
		execSQL(t, pool, `INSERT INTO audit_logs (operation, action_name, action_id, description, status, created_at)
			VALUES ('create', 'x', gen_random_uuid(), 'd', 'success', now() - $1::interval)`, age)
		execSQL(t, pool, `INSERT INTO login_history (user_id, result, created_at)
			VALUES ($1, 'success', now() - $2::interval)`, user, age)
	}
	setPolicy(t, pool, policySpec{"logs", 30, false})
	setPolicy(t, pool, policySpec{"login", 30, true})

	if err := retentionJob(t, pool).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM audit_logs`); n != 2 {
		t.Errorf("audit logs = %d, want 2: the policy is disabled", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM login_history`); n != 1 {
		t.Errorf("login history = %d, want 1: the old row is deleted", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM retention_policies WHERE category = 'logs' AND last_swept_at IS NOT NULL`); n != 0 {
		t.Errorf("the disabled policy is recorded as swept")
	}
}

// An enabled logs policy deletes the old audit logs and keeps the new ones; the category is not
// deleted whole (the deliveries of the notifications are not), so it is not recorded as swept.
func TestLogsAreNotRecordedAsSwept(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	for _, age := range []string{"90 days", "1 day"} {
		execSQL(t, pool, `INSERT INTO audit_logs (operation, action_name, action_id, description, status, created_at)
			VALUES ('create', 'x', gen_random_uuid(), 'd', 'success', now() - $1::interval)`, age)
	}
	setPolicy(t, pool, policySpec{"logs", 30, true})
	if err := retentionJob(t, pool).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM audit_logs`); n != 1 {
		t.Errorf("audit logs = %d, want 1", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM retention_policies WHERE category = 'logs' AND last_swept_at IS NOT NULL`); n != 0 {
		t.Errorf("the logs policy is recorded as swept, want not")
	}
}

// A batch holds at most limit rows, the sessions and their kernels together.
func TestSessionBatchCountsKernels(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	setPolicy(t, pool, policySpec{"sessions", 30, true})
	for range 3 {
		addSession(t, pool, "terminated", 60)
	}
	store, err := workerretention.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	policies, err := store.Enabled(t.Context())
	if err != nil || len(policies) == 0 {
		t.Fatalf("Enabled() = %v, %v", policies, err)
	}
	res, err := store.Delete(t.Context(), policies[0], 4)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 4 || !res.More {
		t.Errorf("Delete() = %+v, want 4 rows (two sessions, two kernels) and more", res)
	}
	if n := count(t, pool, `SELECT count(*) FROM sessions`); n != 1 {
		t.Errorf("sessions left = %d, want 1", n)
	}
}

// Past the retention period the finished app requests are deleted, of a running session too; a
// pending or running request and a finished one within the period stay.
func TestFinishedAppRequestsPastTheRetentionAreDeleted(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	setPolicy(t, pool, policySpec{"sessions", 30, true})
	running := addSession(t, pool, "running", 0)
	add := func(app string, status session.AppRequestStatus, days int) {
		t.Helper()
		execSQL(t, pool, `INSERT INTO session_app_requests (session_id, kernel_id, app_name, operation, status, updated_at)
			SELECT session_id, id, $2, 'start', $3, now() - make_interval(days => $4) FROM kernels WHERE session_id = $1`,
			running, app, string(status), days)
	}
	// The statuses the table accepts, so that a new one is checked against Finished too.
	rows, err := pool.Query(t.Context(), `SELECT m[1] FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([a-z_]+)''', 'g') AS m
		WHERE c.conname = 'ck_session_app_requests_status'`)
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := pgx.CollectRows(rows, pgx.RowTo[session.AppRequestStatus])
	if err != nil {
		t.Fatal(err)
	}
	if len(statuses) == 0 {
		t.Fatal("no status read from the constraint")
	}
	for _, status := range statuses {
		add("old-"+string(status), status, 60)
		add("recent-"+string(status), status, 1)
	}

	if err := retentionJob(t, pool).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, status := range statuses {
		for app, want := range map[string]int{"old-" + string(status): 1, "recent-" + string(status): 1} {
			if app == "old-"+string(status) && status.Finished() {
				want = 0
			}
			if n := count(t, pool, `SELECT count(*) FROM session_app_requests WHERE app_name = $1`, app); n != want {
				t.Errorf("%s: requests = %d, want %d", app, n, want)
			}
		}
	}
	if !sessionExists(t, pool, running) {
		t.Error("the running session is deleted")
	}
}
