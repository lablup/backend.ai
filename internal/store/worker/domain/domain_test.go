package workerdomain_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/api/domain/domainstoretest"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdomain "github.com/lablup/backend.ai/internal/store/worker/domain"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
)

const (
	limit = 10
	hour  = time.Hour
)

type env struct {
	api   *domainstoretest.Env
	store *workerdomain.Store
	// ctx is a context of the worker, the actor of its records.
	ctx context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	s, err := workerdomain.New(pool, notifier(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	return env{api: domainstoretest.New(t, pool), store: s, ctx: requestctx.WithActor(t.Context(), requestctx.WorkerActor())}
}

// requested makes a soft deleted domain whose purge is requested. seed makes the domain, with
// no child: a domain create through the store makes a model-store project.
func (e env) requested(t *testing.T, name string) domain.Domain {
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
func (e env) purging(t *testing.T, name string) domain.Domain {
	t.Helper()
	d := e.requested(t, name)
	if moved, err := e.store.BeginPurge(e.ctx, []entity.DomainID{d.ID}); err != nil || len(moved) != 1 {
		t.Fatalf("begin the purge of %s = %v, %v", name, moved, err)
	}
	return d
}

func (e env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.api.Pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.api.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// project adds a project of d.
func (e env) project(t *testing.T, d domain.Domain) uuid.UUID {
	t.Helper()
	e.exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count)
		VALUES ($1::text, 0, 0, 0) ON CONFLICT DO NOTHING`, "p")
	var id uuid.UUID
	err := e.api.Pool.QueryRow(t.Context(), `INSERT INTO projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts)
		VALUES ('project', $1, 'general', 'p', '{}', '{}') RETURNING id`, d.ID.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// child adds one child of a kind to d.
func (e env) child(t *testing.T, kind string, d domain.Domain) {
	t.Helper()
	switch kind {
	case "project":
		e.project(t, d)
	case "user":
		e.exec(t, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
			VALUES ('u', 0, 0, 0, 0) ON CONFLICT DO NOTHING`)
		e.exec(t, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			SELECT $1::text, $1::text||'@example.com', $2, 'user', 'u', false, rp.id, sp.id FROM rp, sp`, string(d.Name), d.ID.UUID())
	case "vfolder":
		// A vfolder belongs to a project: the project is the child that holds the domain back.
		p := e.project(t, d)
		e.exec(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
			VALUES ('folder', $1, '/mnt/folder', 'user:x', 'general', false, 'rw', 'ready')`, p)
	default:
		t.Fatalf("unknown child %s", kind)
	}
}

func (e env) current(t *testing.T, d domain.Domain) (workerdomain.Row, bool) {
	t.Helper()
	rows, err := e.store.Current(e.ctx, []entity.DomainID{d.ID})
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if len(rows) == 0 {
		return workerdomain.Row{}, false
	}
	return rows[0], true
}

// history returns from_state and to_state of the state rows of d, oldest first, with the
// actor type and the result.
func (e env) history(t *testing.T, d domain.Domain) [][4]string {
	t.Helper()
	rows, err := e.api.Pool.Query(t.Context(), `SELECT COALESCE(from_state, ''), to_state, COALESCE(actor_type, ''), result
		FROM transition_history WHERE target_id = $1 AND category = 'state' ORDER BY created_at, id`, d.ID.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][4]string
	for rows.Next() {
		var r [4]string
		if err := rows.Scan(&r[0], &r[1], &r[2], &r[3]); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestADomainWithoutChildrenIsPurgedInTwoTransitions(t *testing.T) {
	e := newEnv(t)
	d := e.requested(t, "gone")
	before := len(e.history(t, d))

	cands, err := e.store.BeginPurgeCandidates(e.ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.DomainID{d.ID}) {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want the domain", cands, err)
	}
	moved, err := e.store.BeginPurge(e.ctx, []entity.DomainID{d.ID})
	if err != nil || !slices.Equal(moved, []entity.DomainID{d.ID}) {
		t.Fatalf("BeginPurge = %v, %v, want the domain", moved, err)
	}
	if r, ok := e.current(t, d); !ok || r.State != lifecycle.StatePurging || r.Desired != lifecycle.DesiredPurged {
		t.Fatalf("current = %+v, %v, want purging with the purge request", r, ok)
	}

	cands, err = e.store.PurgeCandidates(e.ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.DomainID{d.ID}) {
		t.Fatalf("PurgeCandidates = %v, %v, want the domain", cands, err)
	}
	res, err := e.store.Purge(e.ctx, []entity.DomainID{d.ID})
	if err != nil || !slices.Equal(res.Purged, []entity.DomainID{d.ID}) || len(res.WithChildren) != 0 {
		t.Fatalf("Purge = %+v, %v, want the domain purged", res, err)
	}
	if _, ok := e.current(t, d); ok {
		t.Fatal("the domain row remains after the purge")
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'domain' AND entity_id = $1`, d.ID.UUID()); n != 0 {
		t.Fatalf("graph nodes of the domain = %d, want 0", n)
	}
	got := e.history(t, d)[before:]
	want := [][4]string{
		{"deleted", "purging", "worker", "success"},
		{"purging", "purged", "worker", "success"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
}

func TestThePurgeDeletesTheAppConfigFragmentsOfTheDomain(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "withconfig")
	e.exec(t, `INSERT INTO app_config_definitions (name) VALUES ('theme')`)
	e.exec(t, `INSERT INTO app_config_allow_list (definition_id, scope_type, rank)
		SELECT id, 'domain', 0 FROM app_config_definitions WHERE name = 'theme'`)
	e.exec(t, `INSERT INTO app_config_fragments (definition_id, scope_type, scope_id, settings)
		SELECT id, 'domain', $1, '{}' FROM app_config_definitions WHERE name = 'theme'`, d.ID.UUID())
	e.exec(t, `INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'app_config_fragment', id FROM app_config_fragments`)
	e.exec(t, `INSERT INTO entity_labels (entity_type, entity_id, key, value) SELECT 'app_config_fragment', id, 'k', 'v' FROM app_config_fragments`)

	res, err := e.store.Purge(e.ctx, []entity.DomainID{d.ID})
	if err != nil || !slices.Equal(res.Purged, []entity.DomainID{d.ID}) {
		t.Fatalf("Purge = %+v, %v, want the domain purged", res, err)
	}
	for _, q := range []string{
		`SELECT count(*) FROM app_config_fragments`,
		`SELECT count(*) FROM virtual_entities WHERE entity_type = 'app_config_fragment'`,
		`SELECT count(*) FROM entity_labels WHERE entity_type = 'app_config_fragment'`,
	} {
		if n := e.count(t, q); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
}

func TestADomainWithAChildIsNotPurged(t *testing.T) {
	for _, kind := range []string{"project", "user", "vfolder"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			d := e.purging(t, "parent")
			e.child(t, kind, d)
			before := len(e.history(t, d))

			cands, err := e.store.PurgeCandidates(e.ctx, hour, hour, limit)
			if err != nil || len(cands) != 0 {
				t.Fatalf("PurgeCandidates = %v, %v, want none", cands, err)
			}
			res, err := e.store.Purge(e.ctx, []entity.DomainID{d.ID})
			if err != nil || len(res.Purged) != 0 || !slices.Equal(res.WithChildren, []entity.DomainID{d.ID}) {
				t.Fatalf("Purge = %+v, %v, want the domain with children", res, err)
			}
			if r, ok := e.current(t, d); !ok || r.State != lifecycle.StatePurging {
				t.Fatalf("current = %+v, %v, want the domain kept in purging", r, ok)
			}
			if n := len(e.history(t, d)); n != before {
				t.Fatalf("history rows = %d, want %d: a wait writes nothing", n, before)
			}
		})
	}
}

func TestThePurgeKeepsTheProjectOfADomainWithChildren(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "parent")
	p := e.project(t, d)
	if _, err := e.store.Purge(e.ctx, []entity.DomainID{d.ID}); err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM projects WHERE id = $1`, p); n != 1 {
		t.Fatalf("projects = %d, want the project kept", n)
	}
}

func TestABatchPurgesOnlyTheDomainsWithoutChildren(t *testing.T) {
	e := newEnv(t)
	parent, empty := e.purging(t, "parent"), e.purging(t, "empty")
	e.child(t, "user", parent)

	res, err := e.store.Purge(e.ctx, []entity.DomainID{parent.ID, empty.ID})
	if err != nil {
		t.Fatalf("Purge: %v", err)
	}
	if !slices.Equal(res.Purged, []entity.DomainID{empty.ID}) || !slices.Equal(res.WithChildren, []entity.DomainID{parent.ID}) {
		t.Fatalf("Purge = %+v, want empty purged and parent with children", res)
	}
	if _, ok := e.current(t, parent); !ok {
		t.Fatal("the domain with children was deleted")
	}
}

func TestATransitionOfARowInAnotherStateWritesNothing(t *testing.T) {
	e := newEnv(t)
	requested, purging := e.requested(t, "requested"), e.purging(t, "purging")
	before := len(e.history(t, requested)) + len(e.history(t, purging))

	moved, err := e.store.BeginPurge(e.ctx, []entity.DomainID{purging.ID})
	if err != nil || len(moved) != 0 {
		t.Fatalf("BeginPurge of a purging domain = %v, %v, want none", moved, err)
	}
	res, err := e.store.Purge(e.ctx, []entity.DomainID{requested.ID})
	if err != nil || len(res.Purged) != 0 || len(res.WithChildren) != 0 {
		t.Fatalf("Purge of a deleted domain = %+v, %v, want none", res, err)
	}
	if after := len(e.history(t, requested)) + len(e.history(t, purging)); after != before {
		t.Fatalf("history rows = %d, want %d", after, before)
	}
	if r, ok := e.current(t, requested); !ok || r.State != lifecycle.StateDeleted {
		t.Fatalf("current = %+v, %v, want the deleted domain kept", r, ok)
	}
}

// failure is the last failure of a domain: its state, its attempts and how long ago it was
// updated.
type failure struct {
	state    lifecycle.State
	phase    string
	attempts int
	ago      time.Duration
}

// failed records f as the last failure of d.
func (e env) failed(t *testing.T, d domain.Domain, f failure) {
	t.Helper()
	failures, err := workerhistory.New(e.api.Pool)
	if err != nil {
		t.Fatal(err)
	}
	err = failures.RecordFailures(e.ctx, []worker.FailureRecord{{
		Target:  d.ID.Runtime(),
		Failure: worker.Failure{State: string(f.state), Phase: f.phase},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE transition_history SET attempts = $2, updated_at = now() - make_interval(secs => $3)
		WHERE target_id = $1 AND result = 'failure'`, d.ID.UUID(), f.attempts, f.ago.Seconds())
}

func TestCandidatesWaitForTheBackoffOfTheLastFailure(t *testing.T) {
	const base, maximum = time.Minute, time.Hour
	cases := []struct {
		name     string
		attempts int
		ago      time.Duration
		found    bool
	}{
		{"within base times two to the attempts minus one", 3, 3 * time.Minute, false},
		{"after base times two to the attempts minus one", 3, 5 * time.Minute, true},
		{"many attempts within the maximum", 2000, 59 * time.Minute, false},
		{"many attempts after the maximum", 2000, 61 * time.Minute, true},
	}
	steps := []struct {
		name       string
		make       func(env, *testing.T) domain.Domain
		state      lifecycle.State
		phase      string
		candidates func(env) ([]entity.DomainID, error)
	}{
		{"begin_purge", func(e env, t *testing.T) domain.Domain { return e.requested(t, "failed") }, lifecycle.StateDeleted, "begin_purge",
			func(e env) ([]entity.DomainID, error) {
				return e.store.BeginPurgeCandidates(e.ctx, base, maximum, limit)
			}},
		{"purge", func(e env, t *testing.T) domain.Domain { return e.purging(t, "failed") }, lifecycle.StatePurging, "purge",
			func(e env) ([]entity.DomainID, error) { return e.store.PurgeCandidates(e.ctx, base, maximum, limit) }},
	}
	for _, st := range steps {
		for _, c := range cases {
			t.Run(st.name+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				d := st.make(e, t)
				e.failed(t, d, failure{state: st.state, phase: st.phase, attempts: c.attempts, ago: c.ago})
				cands, err := st.candidates(e)
				if err != nil {
					t.Fatalf("candidates: %v", err)
				}
				if got := slices.Contains(cands, d.ID); got != c.found {
					t.Fatalf("found = %v, want %v", got, c.found)
				}
			})
		}
	}
}

func TestAFailureInAnotherStateDoesNotDelayTheTransition(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "failed")
	e.failed(t, d, failure{state: lifecycle.StateDeleted, phase: "begin_purge", attempts: 1})
	cands, err := e.store.PurgeCandidates(e.ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.DomainID{d.ID}) {
		t.Fatalf("PurgeCandidates = %v, %v, want the domain whose failure was in deleted", cands, err)
	}
}

func TestThePurgeSeesAProjectCommittedWhileItWaitsForTheLock(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "parent")
	tx, err := e.api.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	e.exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count)
		VALUES ('p', 0, 0, 0)`)
	// The insert takes a key share lock on the domain row, which the purge waits for.
	var project uuid.UUID
	err = tx.QueryRow(t.Context(), `INSERT INTO projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts)
		VALUES ('project', $1, 'general', 'p', '{}', '{}') RETURNING id`, d.ID.UUID()).Scan(&project)
	if err != nil {
		t.Fatal(err)
	}

	type purged struct {
		res domain.PurgeResult
		err error
	}
	done := make(chan purged, 1)
	go func() {
		res, err := e.store.Purge(e.ctx, []entity.DomainID{d.ID})
		done <- purged{res, err}
	}()
	for e.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%FOR UPDATE%'`) == 0 {
		select {
		case p := <-done:
			t.Fatalf("Purge = %+v, %v before the project committed, want it to wait for the lock", p.res, p.err)
		default:
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	p := <-done
	if p.err != nil || len(p.res.Purged) != 0 || !slices.Equal(p.res.WithChildren, []entity.DomainID{d.ID}) {
		t.Fatalf("Purge = %+v, %v, want the domain with children", p.res, p.err)
	}
	if n := e.count(t, `SELECT count(*) FROM projects WHERE id = $1`, project); n != 1 {
		t.Fatalf("projects = %d, want the project kept", n)
	}
}

func TestCandidatesReturnAtMostTheLimit(t *testing.T) {
	e := newEnv(t)
	e.requested(t, "one")
	e.requested(t, "two")
	cands, err := e.store.BeginPurgeCandidates(e.ctx, hour, hour, 1)
	if err != nil || len(cands) != 1 {
		t.Fatalf("BeginPurgeCandidates = %v, %v, want one", cands, err)
	}
}

func TestAFailureOfAnotherPhaseDoesNotDelayTheTransition(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "failed")
	e.failed(t, d, failure{state: lifecycle.StatePurging, phase: "other", attempts: 1})
	cands, err := e.store.PurgeCandidates(e.ctx, hour, hour, limit)
	if err != nil || !slices.Equal(cands, []entity.DomainID{d.ID}) {
		t.Fatalf("PurgeCandidates = %v, %v, want the domain whose failure was of another phase", cands, err)
	}
}

// notifier returns a wake-up notifier that sends every 10ms until the test ends.
func notifier(t *testing.T, pool *pgxpool.Pool) *wakeup.Notifier {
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

func TestRequestChildrenWakesTheProjectAndTheUserMachines(t *testing.T) {
	e := newEnv(t)
	d := e.purging(t, "wake")
	e.child(t, "project", d)
	e.child(t, "user", d)
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	conn, err := e.api.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `LISTEN `+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	changed, err := e.store.RequestChildren(ctx, []entity.DomainID{d.ID})
	if err != nil || len(changed) != 1 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	got := map[string]bool{}
	for range 2 {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got[n.Payload] = true
	}
	if !got["project"] || !got["user"] {
		t.Fatalf("payloads = %v, want project and user", got)
	}
}
