package workerfairshare_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	workerfairshare "github.com/lablup/backend.ai/internal/store/worker/fairshare"
)

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scan[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// world is a resource group with one alive agent of 100 cpu, and a user of a project of a domain
// that runs one kernel holding 2 cpu from two hours before now.
type world struct {
	pool                                *pgxpool.Pool
	store                               *workerfairshare.Store
	now                                 time.Time
	group                               entity.ResourceGroupID
	domain, project, user, kernel, slot uuid.UUID
}

func newWorld(t *testing.T) world {
	t.Helper()
	pool := dbtest.New(t)
	store, err := workerfairshare.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	w := world{pool: pool, store: store, now: time.Now().UTC().Truncate(time.Second)}
	w.domain = scan[uuid.UUID](t, pool, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())

	name := "u" + tail()
	exec(t, pool, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name)
	w.user = scan[uuid.UUID](t, pool, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp
		RETURNING id`, name, w.domain)

	policy := "pp" + tail()
	exec(t, pool, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	w.project = scan[uuid.UUID](t, pool, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, "p"+tail(), policy, w.domain)

	profile := scan[uuid.UUID](t, pool, `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fair-share', '{}') RETURNING id`, "sp"+tail())
	group := scan[uuid.UUID](t, pool, `INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ($1, $2) RETURNING id`, "rg"+tail(), profile)
	w.group = entity.NewID[entity.ResourceGroupKind](group)

	w.slot = scan[uuid.UUID](t, pool, `INSERT INTO resource_slot_types (slot_name, slot_type, rank) VALUES ('cpu', 'count', 0)
		ON CONFLICT (slot_name) DO UPDATE SET rank = EXCLUDED.rank RETURNING id`)
	agent := scan[uuid.UUID](t, pool, `INSERT INTO agents (name, resource_group_id, schedulable, version, architecture) VALUES ($1, $2, true, '1', 'x86_64') RETURNING id`, "a"+tail(), group)
	exec(t, pool, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state) VALUES ('node', $1, 'agent', $2, 'alive')`, "a"+tail(), agent)
	exec(t, pool, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity, used) VALUES ($1, $2, 100, 0)`, agent, w.slot)

	session := uuid.Must(uuid.NewV7())
	exec(t, pool, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, 'fair', 'interactive', 0, 1, $2, $3, $4, 'running', 'strict', '{}', 'running', now(), now())`, session, group, w.project, w.user)
	kernelGroup := uuid.Must(uuid.NewV7())
	exec(t, pool, `INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, kernelGroup, session)
	w.kernel = scan[uuid.UUID](t, pool, `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, started_at, state_changed_at, updated_at)
		VALUES ($1, $2, 1, 0, 'main1', 'running', $3, now(), now()) RETURNING id`, session, kernelGroup, w.now.Add(-2*time.Hour))
	exec(t, pool, `INSERT INTO resource_allocations (kernel_id, requested, used, used_at, resource_slot_type_id) VALUES ($1, 2, 2, now(), $2)`, w.kernel, w.slot)
	return w
}

// recorded is what the observation wrote.
type recorded struct {
	records     int
	bucketUsage float64
	observed    time.Time
}

// recorded reads the usage records, the usage of the user buckets and the last observation of the kernel.
func (w world) recorded(t *testing.T) recorded {
	t.Helper()
	return recorded{
		records: scan[int](t, w.pool, `SELECT count(*)::int FROM kernel_usage_records WHERE kernel_id = $1`, w.kernel),
		bucketUsage: scan[float64](t, w.pool, `SELECT COALESCE(sum(s.resource_usage), 0)::float8 FROM user_usage_buckets b
			JOIN user_usage_bucket_slots s ON s.usage_bucket_id = b.id WHERE b.user_id = $1`, w.user),
		observed: scan[time.Time](t, w.pool, `SELECT last_observed_at FROM kernels WHERE id = $1`, w.kernel),
	}
}

func TestObserveTwiceRecordsOnce(t *testing.T) {
	w := newWorld(t)
	first, err := w.store.Observe(t.Context(), w.now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if first.Kernels != 1 || len(first.ResourceGroups) != 1 || first.ResourceGroups[0] != w.group {
		t.Fatalf("first observation = %+v, want the kernel of the group", first)
	}
	afterFirst := w.recorded(t)
	boundary := w.now.Truncate(5 * time.Minute)
	if afterFirst.records != 24 {
		t.Fatalf("records = %d, want the 24 slices of two hours", afterFirst.records)
	}
	if want := 2 * boundary.Sub(w.now.Add(-2*time.Hour)).Seconds(); afterFirst.bucketUsage != want {
		t.Fatalf("bucket usage = %v, want %v", afterFirst.bucketUsage, want)
	}
	if !afterFirst.observed.Equal(boundary) {
		t.Fatalf("last observation = %v, want %v", afterFirst.observed, boundary)
	}
	capacity := scan[float64](t, w.pool, `SELECT max(s.capacity)::float8 FROM domain_usage_bucket_slots s`)
	if capacity != 100 {
		t.Fatalf("capacity = %v, want the capacity of the agent", capacity)
	}

	second, err := w.store.Observe(t.Context(), w.now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if second.Kernels != 0 {
		t.Fatalf("second observation = %+v, want nothing", second)
	}
	if again := w.recorded(t); again.records != afterFirst.records || again.bucketUsage != afterFirst.bucketUsage || !again.observed.Equal(afterFirst.observed) {
		t.Fatalf("after the second run: %+v, want %+v", again, afterFirst)
	}
}

func TestObserveWithoutAStartedKernelWritesNothing(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = NULL, state = 'pending' WHERE id = $1`, w.kernel)
	res, err := w.store.Observe(t.Context(), w.now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kernels != 0 {
		t.Fatalf("observation = %+v, want nothing", res)
	}
	if n := scan[int](t, w.pool, `SELECT count(*)::int FROM kernel_usage_records WHERE kernel_id = $1`, w.kernel); n != 0 {
		t.Fatalf("usage records = %d, want none", n)
	}
	if observed := scan[*time.Time](t, w.pool, `SELECT last_observed_at FROM kernels WHERE id = $1`, w.kernel); observed != nil {
		t.Fatalf("last observation = %v, want NULL", observed)
	}
	if n := scan[int](t, w.pool, `SELECT count(*)::int FROM user_usage_buckets WHERE user_id = $1`, w.user); n != 0 {
		t.Fatalf("user usage buckets = %d, want none", n)
	}
}

func TestObserveOfAKernelStartedLongAgoGoesOnADayAtATime(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = $2 WHERE id = $1`, w.kernel, w.now.Add(-10*24*time.Hour))
	first, err := w.store.Observe(t.Context(), w.now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if first.Kernels != 1 {
		t.Fatalf("first observation = %+v, want the kernel", first)
	}
	if got := w.recorded(t).records; got != 288 {
		t.Fatalf("records after the first pass = %d, want the 288 slices of one day", got)
	}
	passes := 1
	for ; passes < 20; passes++ {
		res, err := w.store.Observe(t.Context(), w.now, 100)
		if err != nil {
			t.Fatal(err)
		}
		if res.Kernels == 0 {
			break
		}
	}
	if passes < 10 || passes >= 20 {
		t.Fatalf("passes = %d, want about 10 for ten days", passes)
	}
	if got, want := w.recorded(t).observed, w.now.Truncate(5*time.Minute); !got.Equal(want) {
		t.Fatalf("last observation = %v, want %v", got, want)
	}
}

// shares is the calculated rows of the user in a text, with the decayed usage of its slots.
func (w world) shares(t *testing.T) string {
	t.Helper()
	return scan[string](t, w.pool, `SELECT concat_ws('|',
			(SELECT concat_ws(',', f.fair_share_factor, f.normalized_usage, f.lookback_start, f.lookback_end, f.last_calculated_at,
				(SELECT string_agg(s.decayed_usage::text, ',' ORDER BY s.resource_slot_type_id) FROM domain_fair_share_slots s WHERE s.fair_share_id = f.id))
				FROM domain_fair_shares f WHERE f.domain_id = $1),
			(SELECT concat_ws(',', f.fair_share_factor, f.normalized_usage, f.lookback_start, f.lookback_end, f.last_calculated_at,
				(SELECT string_agg(s.decayed_usage::text, ',' ORDER BY s.resource_slot_type_id) FROM project_fair_share_slots s WHERE s.fair_share_id = f.id))
				FROM project_fair_shares f WHERE f.project_id = $2),
			(SELECT concat_ws(',', f.fair_share_factor, f.normalized_usage, f.scheduling_rank, f.lookback_start, f.lookback_end, f.last_calculated_at,
				(SELECT string_agg(s.decayed_usage::text, ',' ORDER BY s.resource_slot_type_id) FROM user_fair_share_slots s WHERE s.fair_share_id = f.id))
				FROM user_fair_shares f WHERE f.user_id = $3))`, w.domain, w.project, w.user)
}

func TestCalculateTwiceGivesTheSameResult(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `INSERT INTO project_fair_shares (resource_group_id, project_id, weight) VALUES ($1, $2, 2)`, w.group.UUID(), w.project)
	// The capacity leaves out an agent with a node label value the group does not select.
	unselected := scan[uuid.UUID](t, w.pool, `INSERT INTO agents (name, resource_group_id, schedulable, version, architecture, node_label_value) VALUES ($1, $2, true, '1', 'x86_64', 'unselected') RETURNING id`, "a"+tail(), w.group.UUID())
	exec(t, w.pool, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state) VALUES ('node', $1, 'agent', $2, 'alive')`, "a"+tail(), unselected)
	exec(t, w.pool, `INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity, used) VALUES ($1, $2, 900, 0)`, unselected, w.slot)
	if _, err := w.store.Observe(t.Context(), w.now, 100); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Calculate(t.Context(), w.group, w.now); err != nil {
		t.Fatal(err)
	}
	first := w.shares(t)
	if capacity := scan[float64](t, w.pool, `SELECT max(s.capacity)::float8 FROM user_usage_buckets b
		JOIN user_usage_bucket_slots s ON s.usage_bucket_id = b.id WHERE b.user_id = $1`, w.user); capacity != 100 {
		t.Fatalf("capacity = %v, want 100, the agent of the selected values", capacity)
	}
	factor := scan[float64](t, w.pool, `SELECT fair_share_factor::float8 FROM user_fair_shares WHERE user_id = $1`, w.user)
	if factor <= 0 || factor >= 1 {
		t.Fatalf("user factor = %v, want a value below 1 for a user with usage", factor)
	}
	if rank := scan[int](t, w.pool, `SELECT scheduling_rank FROM user_fair_shares WHERE user_id = $1`, w.user); rank != 1 {
		t.Fatalf("rank = %d, want 1", rank)
	}
	if weight := scan[float64](t, w.pool, `SELECT weight::float8 FROM project_fair_shares WHERE project_id = $1`, w.project); weight != 2 {
		t.Fatalf("weight = %v, want the weight an administrator set", weight)
	}

	if err := w.store.Calculate(t.Context(), w.group, w.now); err != nil {
		t.Fatal(err)
	}
	if second := w.shares(t); second != first {
		t.Fatalf("second calculation = %q, want %q", second, first)
	}
}

func TestCalculateLeavesAMissingResourceGroup(t *testing.T) {
	w := newWorld(t)
	missing := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	if err := w.store.Calculate(t.Context(), missing, w.now); err != nil {
		t.Fatal(err)
	}
}

// replica is a replica holding 2 cpu that started at started, of a deployment of the user in
// the project. runtimeID is nil for a replica that runs as a session.
func (w world) replica(t *testing.T, runtimeID *string, started time.Time) uuid.UUID {
	t.Helper()
	deployment, id := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			// The rows name no revision or replica group.
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count)
				VALUES ($1, 'd-'||$1::uuid::text, $2, $3, $4, $5, 'ready', 'ready', now(), now(), 1)`, []any{deployment, w.user, w.project, w.domain, w.group.UUID()}},
			{`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id, started_at)
				VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'running', now(), 'active', $3, $4)`, []any{id, deployment, runtimeID, started}},
			{`INSERT INTO resource_allocations (replica_id, requested, used, used_at, resource_slot_type_id) VALUES ($1, 2, 2, now(), $2)`, []any{id, w.slot}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// replicaUsage is the usage the records of the replica hold.
func (w world) replicaUsage(t *testing.T, id uuid.UUID) float64 {
	t.Helper()
	return scan[float64](t, w.pool, `SELECT COALESCE(sum(s.resource_usage), 0)::float8 FROM kernel_usage_records r
		JOIN kernel_usage_record_slots s ON s.kernel_usage_record_id = r.id WHERE r.replica_id = $1`, id)
}

func (w world) projectUsage(t *testing.T) float64 {
	t.Helper()
	return scan[float64](t, w.pool, `SELECT COALESCE(sum(s.resource_usage), 0)::float8 FROM project_usage_buckets b
		JOIN project_usage_bucket_slots s ON s.usage_bucket_id = b.id WHERE b.project_id = $1`, w.project)
}

func TestObserveOfAnEndedReplicaRecordsItsRunOnce(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = NULL, state = 'pending' WHERE id = $1`, w.kernel)
	pod := "pod-" + tail()
	id := w.replica(t, &pod, w.now.Add(-time.Hour))
	exec(t, w.pool, `UPDATE replicas SET state = 'terminated', traffic = 'inactive', terminated_at = $2 WHERE id = $1`, id, w.now.Add(-30*time.Minute))

	for range 2 {
		if _, err := w.store.Observe(t.Context(), w.now, 100); err != nil {
			t.Fatal(err)
		}
		want := 2 * (30 * time.Minute).Seconds()
		if got, project := w.replicaUsage(t, id), w.projectUsage(t); got != want || project != want {
			t.Fatalf("usage of the records = %v, of the project = %v, want %v", got, project, want)
		}
	}
}

func TestObserveOfAReplicaThatEndedAfterAnObservationAddsTheRestOnce(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = NULL, state = 'pending' WHERE id = $1`, w.kernel)
	pod := "pod-" + tail()
	started := w.now.Add(-time.Hour)
	id := w.replica(t, &pod, started)
	if _, err := w.store.Observe(t.Context(), w.now, 100); err != nil {
		t.Fatal(err)
	}
	ended := w.now.Add(10 * time.Minute)
	exec(t, w.pool, `UPDATE replicas SET state = 'terminated', traffic = 'inactive', terminated_at = $2 WHERE id = $1`, id, ended)

	for range 2 {
		if _, err := w.store.Observe(t.Context(), ended.Add(time.Hour), 100); err != nil {
			t.Fatal(err)
		}
		want := 2 * ended.Sub(started).Seconds()
		if got, project := w.replicaUsage(t, id), w.projectUsage(t); got != want || project != want {
			t.Fatalf("usage of the records = %v, of the project = %v, want %v", got, project, want)
		}
	}
}

func TestObserveOfARunningReplicaStopsAtTheLastBoundary(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = NULL, state = 'pending' WHERE id = $1`, w.kernel)
	pod := "pod-" + tail()
	started := w.now.Add(-time.Hour)
	id := w.replica(t, &pod, started)
	// A replica that runs as a session is recorded by its kernels.
	ofSession := w.replica(t, nil, started)

	res, err := w.store.Observe(t.Context(), w.now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kernels != 1 {
		t.Fatalf("observation = %+v, want the replica without a session", res)
	}
	boundary := w.now.Truncate(5 * time.Minute)
	if got := scan[time.Time](t, w.pool, `SELECT last_observed_at FROM replicas WHERE id = $1`, id); !got.Equal(boundary) {
		t.Fatalf("last observation = %v, want %v", got, boundary)
	}
	if got, want := w.replicaUsage(t, id), 2*boundary.Sub(started).Seconds(); got != want {
		t.Fatalf("usage = %v, want %v", got, want)
	}
	if got := w.replicaUsage(t, ofSession); got != 0 {
		t.Fatalf("usage of the replica of a session = %v, want none", got)
	}
}

func TestObserveOfAReplicaWithoutAllocationWaitsAndCountsFromItsStart(t *testing.T) {
	w := newWorld(t)
	exec(t, w.pool, `UPDATE kernels SET started_at = NULL, state = 'pending' WHERE id = $1`, w.kernel)
	pod := "pod-" + tail()
	started := w.now.Add(-time.Hour)
	id := w.replica(t, &pod, started)
	exec(t, w.pool, `DELETE FROM resource_allocations WHERE replica_id = $1`, id)
	if res, err := w.store.Observe(t.Context(), w.now, 100); err != nil || res.Kernels != 0 {
		t.Fatalf("observation = %+v, %v; want nothing", res, err)
	}
	exec(t, w.pool, `INSERT INTO resource_allocations (replica_id, requested, used, used_at, resource_slot_type_id)
		VALUES ($1, 2, 2, now(), $2)`, id, w.slot)
	if _, err := w.store.Observe(t.Context(), w.now, 100); err != nil {
		t.Fatal(err)
	}
	if got, want := w.replicaUsage(t, id), 2*w.now.Truncate(5*time.Minute).Sub(started).Seconds(); got != want {
		t.Fatalf("usage = %v, want %v", got, want)
	}
}
