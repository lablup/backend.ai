package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/history"
	workerfairshare "github.com/lablup/backend.ai/internal/store/worker/fairshare"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
)

// sessionIn makes a session of the owner in state with its node and returns its id.
func (e storeProjectEnv) sessionIn(t *testing.T, project uuid.UUID, state string) uuid.UUID {
	t.Helper()
	id := e.scan(t, `INSERT INTO sessions (name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state,
			agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, terminated_at)
		VALUES (gen_random_uuid()::text, 'interactive', 0, 1, $1, $2, $3, $4::text, 'strict', '{}', 'terminated', now(), now(),
			CASE WHEN $4::text IN ('terminated', 'cancelled') THEN now() END) RETURNING id`, e.group, project, e.owner, state)
	e.node(t, "session", id)
	return id
}

// endedSession is a session that can be deleted: terminated, with count kernels that ran, are
// released and observed and have a record of the runtime. It returns every id of it.
func (e storeProjectEnv) endedSession(t *testing.T, project uuid.UUID, count int) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	session := e.sessionIn(t, project, "terminated")
	group := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', $3)`, group, session, count)
	e.exec(t, `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, started_at,
			terminated_at, released_at, last_observed_at, state_changed_at, updated_at)
		SELECT $1, $2, i, i - 1, 'main' || i::text, 'terminated', now() - interval '1 hour', now(), now(), now(), now(), now()
		FROM generate_series(1, $3::int) AS i`, session, group, count)
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state)
		SELECT 'kernel', k.id::text, 'kernel', k.id, 'terminated' FROM kernels k WHERE k.session_id = $1`, session)
	ids := []uuid.UUID{session}
	for _, line := range e.lines(t, `SELECT id::text FROM kernels WHERE session_id = $1`, session) {
		ids = append(ids, uuid.MustParse(line))
	}
	return session, ids
}

// sessionGroup makes a session group of the project with its node.
func (e storeProjectEnv) sessionGroup(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	id := e.scan(t, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
		VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, project, e.owner)
	e.node(t, "session_group", id)
	return id
}

// sessionTemplate makes a session template of the project with its node.
func (e storeProjectEnv) sessionTemplate(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	id := e.scan(t, `INSERT INTO session_templates (name, domain_id, project_id, user_id, session_type, cluster_mode, ingress_frontends_specified, state)
		VALUES ($1, $2, $3, $4, 'interactive', 'single-node', false, 'ready') RETURNING id`, "t"+tail(), e.domain, project, e.owner)
	e.node(t, "session_template", id)
	return id
}

// sessionAddress gives the session an ingress with a frontend no release was asked for.
func (e storeProjectEnv) sessionAddress(t *testing.T, session uuid.UUID) {
	t.Helper()
	backend := e.scan(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, ingress_id, app_name) SELECT entity_type, entity_id, id, 'jupyter' FROM i RETURNING id`, session)
	name, frontend := "a"+tail(), uuid.Must(uuid.NewV7())
	e.exec(t, `WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = 'public' AND is_default),
		f AS (INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT $1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), id, $3::text, 443 FROM g),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, $3::text, $1 FROM g)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 443, $1 FROM g`, frontend, backend, name)
}

// observe runs the fair share observation once.
func (e storeProjectEnv) observe(t *testing.T) {
	t.Helper()
	s, err := workerfairshare.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Observe(e.ctx, time.Now(), 100); err != nil {
		t.Fatal(err)
	}
}

// sessionLeft reads the rows of ids and of what hangs on them, one line a row.
func (e storeProjectEnv) sessionLeft(t *testing.T, ids []uuid.UUID) []string {
	t.Helper()
	return e.lines(t, `SELECT line FROM (
			SELECT 'session ' || id AS line FROM sessions WHERE id = ANY($1::uuid[])
			UNION ALL SELECT 'kernel ' || id FROM kernels WHERE id = ANY($1::uuid[])
			UNION ALL SELECT 'session group ' || id FROM session_groups WHERE id = ANY($1::uuid[])
			UNION ALL SELECT 'session template ' || id FROM session_templates WHERE id = ANY($1::uuid[])
			UNION ALL SELECT 'node ' || entity_id FROM virtual_entities WHERE entity_id = ANY($1::uuid[])
			UNION ALL SELECT 'object ' || external_id FROM runtime_objects
				WHERE external_id IN (SELECT i::text FROM unnest($1::uuid[]) AS i)
		) x ORDER BY line`, ids)
}

// records makes the records of a session that stay: usage, its bucket, a transition and an
// audit log. It returns what keptRecords reads of them.
func (e storeProjectEnv) records(t *testing.T, project, session uuid.UUID) []string {
	t.Helper()
	e.exec(t, `INSERT INTO kernel_usage_records (id, kernel_id, session_id, user_id, project_id, domain_id, resource_group_id, period_start, period_end)
		SELECT uuid_generate_v7(), k.id, k.session_id, $2, $3, $4, $5, now() - interval '5 minutes', now()
		FROM kernels k WHERE k.session_id = $1`, session, e.owner, project, e.domain, e.group)
	e.exec(t, `INSERT INTO project_usage_buckets (resource_group_id, domain_id, project_id, period_start, period_end)
		VALUES ($1, $2, $3, current_date, current_date)`, e.group, e.domain, project)
	e.exec(t, `INSERT INTO audit_logs (operation, action_name, action_id, description, status, created_at)
		VALUES ('create', 'x', gen_random_uuid(), $1, 'success', now())`, "session "+session.String())
	err := pgx.BeginFunc(e.ctx, e.pool, func(tx pgx.Tx) error {
		return history.New().Record(e.ctx, tx, history.Changes{States: []history.StateChange{{
			Target: entity.NewID[entity.SessionKind](session).Runtime(),
			From:   lifecycle.State("terminating"), To: lifecycle.State("terminated"),
		}}})
	})
	if err != nil {
		t.Fatal(err)
	}
	return e.keptRecords(t, project, session)
}

func (e storeProjectEnv) keptRecords(t *testing.T, project, session uuid.UUID) []string {
	t.Helper()
	return e.lines(t, `SELECT line FROM (
			SELECT 'usage ' || id AS line FROM kernel_usage_records WHERE project_id = $1
			UNION ALL SELECT 'bucket ' || id FROM project_usage_buckets WHERE project_id = $1
			UNION ALL SELECT 'history ' || id FROM transition_history WHERE target_id = $2
			UNION ALL SELECT 'audit ' || id FROM audit_logs WHERE description = 'session ' || $2::uuid::text
		) x ORDER BY line`, project, session)
}

func (e storeProjectEnv) sessionCandidates(t *testing.T, s *workerproject.Store) []entity.ProjectID {
	t.Helper()
	ids, err := s.DeleteSessionsCandidates(e.ctx, time.Second, time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e storeProjectEnv) deleteSessions(t *testing.T, s *workerproject.Store, ids, want []entity.ProjectID) {
	t.Helper()
	changed, err := s.DeleteSessions(e.ctx, ids)
	if err != nil || !slices.Equal(changed, want) {
		t.Fatalf("changed = %v, %v, want %v", changed, err, want)
	}
}

func projectIDsOf(ids ...uuid.UUID) []entity.ProjectID {
	out := make([]entity.ProjectID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.NewID[entity.ProjectKind](id))
	}
	return out
}

func TestDeleteSessionsEmptiesAPurgingProject(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	s := e.batchOfTwo(t)
	purging, ready, deleted := e.project(t, true), e.project(t, false), e.project(t, false)
	e.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted)
	rows := map[uuid.UUID][]uuid.UUID{}
	sessions := map[uuid.UUID]uuid.UUID{}
	for _, p := range []uuid.UUID{purging, ready, deleted} {
		// More kernels than a batch.
		session, ids := e.endedSession(t, p, 5)
		sessions[p], rows[p] = session, ids
		for range 3 {
			_, ids := e.endedSession(t, p, 1)
			rows[p] = append(rows[p], ids...)
		}
		rows[p] = append(rows[p], e.sessionIn(t, p, "cancelled"))
		group := e.sessionGroup(t, p)
		e.exec(t, `UPDATE sessions SET session_group_id = $2 WHERE id = $1`, session, group)
		rows[p] = append(rows[p], group, e.sessionGroup(t, p), e.sessionGroup(t, p))
		for range 3 {
			rows[p] = append(rows[p], e.sessionTemplate(t, p))
		}
	}
	recorded := sessions[purging]
	kept := e.records(t, purging, recorded)
	others := map[uuid.UUID][]string{ready: e.sessionLeft(t, rows[ready]), deleted: e.sessionLeft(t, rows[deleted])}
	ids, only := projectIDsOf(purging, ready, deleted), projectIDsOf(purging)

	if got := e.sessionCandidates(t, s); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	e.deleteSessions(t, s, ids, only)
	if got := e.sessionLeft(t, rows[purging]); len(got) != 0 {
		t.Errorf("rows left: %v", got)
	}
	for p, before := range others {
		if got := e.sessionLeft(t, rows[p]); !slices.Equal(got, before) {
			t.Errorf("the rows of %s changed: %v, want %v", p, got, before)
		}
	}
	e.deleteSessions(t, s, ids, nil)
	if got := e.sessionCandidates(t, s); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}

	res, err := s.Purge(e.ctx, only)
	if err != nil || !slices.Equal(res.Purged, only) {
		t.Fatalf("purge = %+v, %v, want %v purged", res, err, only)
	}
	if got := e.lines(t, `SELECT id::text FROM projects WHERE id = $1`, purging); len(got) != 0 {
		t.Fatalf("the project is left: %v", got)
	}
	// The purge of the project adds nothing and takes nothing of the records.
	if got := e.keptRecords(t, purging, recorded); !slices.Equal(got, kept) {
		t.Fatalf("records = %v, want %v", got, kept)
	}
}

func TestDeleteSessionsGoesOnAfterAFailure(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	s := e.batchOfTwo(t)
	project := e.project(t, true)
	var all []uuid.UUID
	var last uuid.UUID
	// The ids grow, so the refused session is in the last batch.
	for range 5 {
		session, ids := e.endedSession(t, project, 1)
		last, all = session, append(all, ids...)
	}
	e.exec(t, `CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''refused''; END'`)
	e.exec(t, fmt.Sprintf(`CREATE TRIGGER refuse_delete BEFORE DELETE ON sessions FOR EACH ROW
		WHEN (OLD.id = '%s') EXECUTE FUNCTION refuse_delete()`, last))
	only := projectIDsOf(project)

	e.wakesProject(t, func(ctx context.Context) error {
		_, err := s.DeleteSessions(ctx, only)
		return err
	})
	left := e.lines(t, `SELECT id::text FROM sessions WHERE project_id = $1`, project)
	if len(left) == 0 || len(left) == 5 {
		t.Fatalf("sessions left = %v, want the first batches gone", left)
	}

	e.exec(t, `DROP TRIGGER refuse_delete ON sessions`)
	e.deleteSessions(t, s, only, only)
	if got := e.sessionLeft(t, all); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
}

func TestDeleteSessionsSkipsASessionAnotherTransactionHolds(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	s := e.batchOfTwo(t)
	project := e.project(t, true)
	// The held session is the first in the order of the ids.
	held, heldIDs := e.endedSession(t, project, 1)
	var others []uuid.UUID
	for range 3 {
		_, ids := e.endedSession(t, project, 1)
		others = append(others, ids...)
	}
	only := projectIDsOf(project)
	// A call that waits for the held row ends with the deadline.
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	bounded := e
	bounded.ctx = ctx
	before := e.sessionLeft(t, heldIDs)

	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		// The lock the delete of a deployment takes on the session of its replica.
		if _, err := tx.Exec(ctx, `SELECT id FROM sessions WHERE id = $1 FOR NO KEY UPDATE`, held); err != nil {
			return err
		}
		bounded.deleteSessions(t, s, only, only)
		if got := e.sessionLeft(t, others); len(got) != 0 {
			t.Errorf("rows left: %v", got)
		}
		bounded.deleteSessions(t, s, only, nil)
		if got := e.sessionLeft(t, heldIDs); !slices.Equal(got, before) {
			t.Errorf("rows = %v, want %v", got, before)
		}
		if got := e.sessionCandidates(t, s); !slices.Equal(got, only) {
			t.Errorf("candidates = %v, want %v", got, only)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	e.deleteSessions(t, s, only, only)
	if got := e.sessionLeft(t, heldIDs); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
}

func TestDeleteSessionsKeepsWhatIsNotDone(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project, other := e.project(t, true), e.project(t, false)
	var kept []uuid.UUID

	running := e.sessionIn(t, project, "running")
	kept = append(kept, running)

	unreleased, ids := e.endedSession(t, project, 2)
	e.exec(t, `UPDATE kernels SET released_at = NULL WHERE session_id = $1 AND cluster_idx = 1`, unreleased)
	kept = append(kept, ids...)

	unobserved, ids := e.endedSession(t, project, 1)
	e.exec(t, `UPDATE kernels SET last_observed_at = now() - interval '30 minutes' WHERE session_id = $1`, unobserved)
	kept = append(kept, ids...)

	serving, ids := e.endedSession(t, project, 1)
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
		VALUES ('session_app_service', $1::uuid::text, 'session', $1::uuid)`, serving)
	kept = append(kept, ids...)

	addressed, ids := e.endedSession(t, project, 1)
	e.sessionAddress(t, addressed)
	e.exec(t, `UPDATE ingresses SET desired_state = 'purged' WHERE entity_id = $1`, addressed)
	kept = append(kept, ids...)

	awaited, ids := e.endedSession(t, project, 1)
	waiting := e.sessionIn(t, other, "pending")
	e.exec(t, `INSERT INTO session_dependencies (session_id, depends_on) VALUES ($1, $2)`, waiting, awaited)
	kept = append(kept, ids...)

	before := e.sessionLeft(t, kept)
	only := projectIDsOf(project)
	if got := e.sessionCandidates(t, e.store); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	e.deleteSessions(t, e.store, only, nil)
	if got := e.sessionLeft(t, kept); !slices.Equal(got, before) {
		t.Fatalf("rows = %v, want %v", got, before)
	}

	// The release is recorded and the fair share observation records the usage.
	e.exec(t, `UPDATE kernels SET released_at = now() WHERE session_id = $1`, unreleased)
	e.observe(t)
	e.deleteSessions(t, e.store, only, only)
	for _, id := range []uuid.UUID{unreleased, unobserved} {
		if got := e.sessionLeft(t, []uuid.UUID{id}); len(got) != 0 {
			t.Errorf("rows left: %v", got)
		}
	}
}

func TestDeleteSessionsDoesNotWaitForKernelsWithNothingToRecord(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	var all []uuid.UUID
	add := func(change string) {
		session, ids := e.endedSession(t, project, 1)
		e.exec(t, `UPDATE kernels SET last_observed_at = NULL WHERE session_id = $1`, session)
		e.exec(t, change, session)
		all = append(all, ids...)
	}
	add(`UPDATE kernels SET started_at = NULL WHERE session_id = $1`)
	add(`UPDATE sessions SET user_id = NULL WHERE id = $1`)
	add(`UPDATE kernels SET started_at = now() - interval '41 days', terminated_at = now() - interval '40 days' WHERE session_id = $1`)
	// A cancelled kernel is not released.
	add(`UPDATE kernels SET state = 'cancelled', started_at = NULL, released_at = NULL WHERE session_id = $1`)
	only := projectIDsOf(project)

	e.deleteSessions(t, e.store, only, only)
	if got := e.sessionLeft(t, all); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
}

func TestDeleteSessionsReleasesTheAddressesFirst(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	session, ids := e.endedSession(t, project, 1)
	e.sessionAddress(t, session)
	only := projectIDsOf(project)

	if got := e.sessionCandidates(t, e.store); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	e.deleteSessions(t, e.store, only, only)
	state := e.lines(t, `SELECT i.desired_state || ' ' || f.state FROM ingresses i
		JOIN ingress_frontends f ON f.ingress_id = i.id WHERE i.entity_id = $1`, session)
	if !slices.Equal(state, []string{"purged releasing"}) {
		t.Fatalf("ingress = %v, want it wanted purged with a releasing frontend", state)
	}
	if got := e.sessionCandidates(t, e.store); len(got) != 0 {
		t.Fatalf("candidates = %v, want none while the address is open", got)
	}

	// The worker closes the address and removes the frontend and the ingress.
	e.exec(t, `DELETE FROM ingress_frontends WHERE ingress_id IN (SELECT id FROM ingresses WHERE entity_id = $1)`, session)
	e.exec(t, `DELETE FROM ingresses WHERE entity_id = $1`, session)
	e.deleteSessions(t, e.store, only, only)
	if got := e.sessionLeft(t, ids); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
}

func TestDeleteDeploymentsWaitsForTheUsageOfItsReplicas(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	deployment, ids := e.released(t, project, true)
	replica := e.replica(t, deployment)
	e.exec(t, `UPDATE replicas SET state = 'terminated', traffic = 'inactive', runtime_id = $2::text,
		started_at = now() - interval '1 hour', terminated_at = now() WHERE id = $1`, replica, "r"+tail())
	only := projectIDsOf(project)
	before := e.left(t, ids)

	if got := e.deleteCandidates(t, e.store); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	e.deleteDeployments(t, e.store, only, nil)
	if got := e.left(t, ids); !slices.Equal(got, before) {
		t.Fatalf("rows = %v, want %v", got, before)
	}

	e.observe(t)
	e.deleteDeployments(t, e.store, only, only)
	if got := e.left(t, ids); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
	if got := e.lines(t, `SELECT id::text FROM kernel_usage_records WHERE project_id = $1`, project); len(got) == 0 {
		t.Fatal("the usage of the replica is not recorded")
	}
}
