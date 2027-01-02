package app_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// batchOfTwo is the project store deleting two rows a transaction.
func (e storeProjectEnv) batchOfTwo(t *testing.T) *workerproject.Store {
	t.Helper()
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerproject.New(workerproject.Deps{
		Pool: e.pool, Wake: storeNotifier(t, e.pool), Deployments: deployments, Sessions: workersession.NewReplicaSessions(),
	}, workerproject.Options{DeleteBatch: 2})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e storeProjectEnv) node(t *testing.T, typ string, id uuid.UUID) {
	t.Helper()
	e.exec(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, typ, id)
}

// ended makes a terminated deployment with its node.
func (e storeProjectEnv) ended(t *testing.T, project uuid.UUID) uuid.UUID {
	t.Helper()
	id := e.deployment(t, project)
	e.exec(t, `UPDATE deployments SET state = 'terminated', desired_state = 'terminated', terminated_at = now() WHERE id = $1`, id)
	e.node(t, "deployment", id)
	return id
}

// replicaGroup makes a terminated replica group of the deployment, with a session group and its
// node when sessions is set, and returns both ids.
func (e storeProjectEnv) replicaGroup(t *testing.T, project, deployment uuid.UUID, sessions bool) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	var sessionGroup *uuid.UUID
	var made []uuid.UUID
	if sessions {
		id := e.scan(t, `INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
			VALUES ($1, $2, 'spread', 'preferred') RETURNING id`, project, e.owner)
		e.node(t, "session_group", id)
		sessionGroup, made = &id, []uuid.UUID{id}
	}
	group := e.scan(t, `INSERT INTO replica_groups (deployment_id, desired_current_replica_count, desired_target_replica_count, traffic_weight,
		session_group_id, state, state_changed_at) VALUES ($1, 0, 0, 0, $2, 'terminated', now()) RETURNING id`, deployment, sessionGroup)
	return group, append(made, group)
}

// service records the deletion of the app Service of the replica group with the state.
func (e storeProjectEnv) service(t *testing.T, replicaGroup uuid.UUID, state string) {
	t.Helper()
	e.exec(t, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at)
		VALUES ('app_service', $1::uuid::text, 'replica_group', $1::uuid, $2, now())`, replicaGroup, state)
}

// released makes an ended deployment whose app Service is deleted and returns it with every id
// that goes with it.
func (e storeProjectEnv) released(t *testing.T, project uuid.UUID, sessions bool) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	deployment := e.ended(t, project)
	group, ids := e.replicaGroup(t, project, deployment, sessions)
	e.service(t, group, "deleted")
	return deployment, append(ids, deployment)
}

// address gives the deployment an ingress with a frontend no release was asked for.
func (e storeProjectEnv) address(t *testing.T, deployment uuid.UUID) {
	t.Helper()
	backend := e.scan(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, ingress_id) SELECT entity_type, entity_id, id FROM i RETURNING id`, deployment)
	name, frontend := "a"+tail(), uuid.Must(uuid.NewV7())
	e.exec(t, `WITH g AS (SELECT id FROM ingress_gateway_groups WHERE purpose = 'public' AND is_default),
		f AS (INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port)
			SELECT $1, (SELECT ingress_id FROM ingress_backends WHERE id = $2), id, $3::text, 443 FROM g),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT id, $3::text, $1 FROM g)
		INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT id, 443, $1 FROM g`, frontend, backend, name)
}

// endedGroup makes a terminated deployment group with two components, one depending on the
// other with an access token, and returns its id and the token.
func (e storeProjectEnv) endedGroup(t *testing.T, project, component uuid.UUID) []uuid.UUID {
	t.Helper()
	group := e.groupOf(t, project, component, "terminated")
	e.node(t, "deployment_group", group)
	session := uuid.Must(uuid.NewV7())
	e.node(t, "session", session)
	token := e.scan(t, `WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id)
		INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at)
		SELECT uuid_generate_v7(), i.id, sha256(gen_random_uuid()::text::bytea), now() + interval '1 hour' FROM i RETURNING id`, session)
	e.exec(t, `WITH b AS (INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
			VALUES ($1, 'b', 'deployment', uuid_generate_v7(), '{}', 'terminated') RETURNING id)
		INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
		SELECT b.id, c.id, $2 FROM b, deployment_group_components c WHERE c.deployment_group_id = $1 AND c.name = 'a'`, group, token)
	return []uuid.UUID{group, token}
}

// left reads the rows of ids and of what hangs on them, one line a row.
func (e storeProjectEnv) left(t *testing.T, ids []uuid.UUID) []string {
	t.Helper()
	return e.lines(t, `SELECT line FROM (
			SELECT 'deployment ' || id AS line FROM deployments WHERE id = ANY($1)
			UNION ALL SELECT 'replica group ' || id FROM replica_groups WHERE id = ANY($1)
			UNION ALL SELECT 'session group ' || id FROM session_groups WHERE id = ANY($1)
			UNION ALL SELECT 'deployment group ' || id FROM deployment_groups WHERE id = ANY($1)
			UNION ALL SELECT 'node ' || entity_id FROM virtual_entities WHERE entity_id = ANY($1)
			UNION ALL SELECT 'service ' || external_id FROM runtime_objects WHERE target_id = ANY($1)
			UNION ALL SELECT 'ingress ' || id FROM ingresses WHERE entity_id = ANY($1)
			UNION ALL SELECT 'token ' || id FROM ingress_access_tokens WHERE id = ANY($1)
		) x ORDER BY line`, ids)
}

func (e storeProjectEnv) deleteCandidates(t *testing.T, s *workerproject.Store) []entity.ProjectID {
	t.Helper()
	ids, err := s.DeleteDeploymentsCandidates(e.ctx, time.Second, time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func (e storeProjectEnv) deleteDeployments(t *testing.T, s *workerproject.Store, ids []entity.ProjectID, want []entity.ProjectID) {
	t.Helper()
	changed, err := s.DeleteDeployments(e.ctx, ids)
	if err != nil || !slices.Equal(changed, want) {
		t.Fatalf("changed = %v, %v, want %v", changed, err, want)
	}
}

func TestDeleteDeploymentsDeletesTheEndedRowsOfAPurgingProject(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	s := e.batchOfTwo(t)
	purging, ready, deleted := e.project(t, true), e.project(t, false), e.project(t, false)
	e.exec(t, `UPDATE projects SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted)
	rows := map[uuid.UUID][]uuid.UUID{}
	for _, p := range []uuid.UUID{purging, ready, deleted} {
		var component uuid.UUID
		// More than two batches, the last of them with no session group.
		for i := range 5 {
			d, ids := e.released(t, p, i < 4)
			component, rows[p] = d, append(rows[p], ids...)
		}
		rows[p] = append(rows[p], e.endedGroup(t, p, component)...)
	}
	others := map[uuid.UUID][]string{ready: e.left(t, rows[ready]), deleted: e.left(t, rows[deleted])}
	ids := []entity.ProjectID{
		entity.NewID[entity.ProjectKind](purging), entity.NewID[entity.ProjectKind](ready), entity.NewID[entity.ProjectKind](deleted),
	}
	only := ids[:1]

	if got := e.deleteCandidates(t, s); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	e.deleteDeployments(t, s, ids, only)
	if got := e.left(t, rows[purging]); len(got) != 0 {
		t.Errorf("rows left: %v", got)
	}
	for p, before := range others {
		if got := e.left(t, rows[p]); !slices.Equal(got, before) {
			t.Errorf("the rows of %s changed: %v, want %v", p, got, before)
		}
	}
	e.deleteDeployments(t, s, ids, nil)
	if got := e.deleteCandidates(t, s); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
}

func TestDeleteDeploymentsKeepsWhatIsNotReleasedOrEnded(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	var kept []uuid.UUID

	running := e.deployment(t, project)
	kept = append(kept, running)

	unrecorded := e.ended(t, project)
	_, ids := e.replicaGroup(t, project, unrecorded, true)
	kept = append(append(kept, ids...), unrecorded)

	// One of the two Services is not deleted.
	failed, ids := e.released(t, project, true)
	group, more := e.replicaGroup(t, project, failed, true)
	e.service(t, group, "delete_failed")
	kept = append(append(kept, ids...), more...)

	addressed, ids := e.released(t, project, true)
	e.address(t, addressed)
	e.exec(t, `UPDATE ingresses SET desired_state = 'purged' WHERE entity_id = $1`, addressed)
	kept = append(kept, ids...)

	component, ids := e.released(t, project, true)
	unfinished := e.groupOf(t, project, component, "terminating")
	kept = append(append(kept, ids...), unfinished)

	before := e.left(t, kept)
	if got := e.deleteCandidates(t, e.store); len(got) != 0 {
		t.Fatalf("candidates = %v, want none", got)
	}
	e.deleteDeployments(t, e.store, []entity.ProjectID{entity.NewID[entity.ProjectKind](project)}, nil)
	if got := e.left(t, kept); !slices.Equal(got, before) {
		t.Fatalf("rows = %v, want %v", got, before)
	}
}

func TestDeleteDeploymentsReleasesTheAddressesFirst(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	project := e.project(t, true)
	deployment, ids := e.released(t, project, true)
	e.address(t, deployment)
	only := []entity.ProjectID{entity.NewID[entity.ProjectKind](project)}

	if got := e.deleteCandidates(t, e.store); !slices.Equal(got, only) {
		t.Fatalf("candidates = %v, want %v", got, only)
	}
	e.deleteDeployments(t, e.store, only, only)
	state := e.lines(t, `SELECT i.desired_state || ' ' || f.state FROM ingresses i
		JOIN ingress_frontends f ON f.ingress_id = i.id WHERE i.entity_id = $1`, deployment)
	if !slices.Equal(state, []string{"purged releasing"}) {
		t.Fatalf("ingress = %v, want it wanted purged with a releasing frontend", state)
	}
	ingress := e.scan(t, `SELECT id FROM ingresses WHERE entity_id = $1`, deployment)
	if got, want := e.requests(t), map[uuid.UUID]string{ingress: "->purged"}; !maps.Equal(got, want) {
		t.Fatalf("desired_state records = %v, want %v", got, want)
	}
	if got := e.lines(t, `SELECT id::text FROM deployments WHERE id = $1`, deployment); len(got) != 1 {
		t.Fatal("the deployment is deleted before its address is closed")
	}
	if got := e.deleteCandidates(t, e.store); len(got) != 0 {
		t.Fatalf("candidates = %v, want none while the address is open", got)
	}

	// The worker closes the address and removes the frontend and the ingress.
	e.exec(t, `DELETE FROM ingress_frontends WHERE ingress_id IN (SELECT id FROM ingresses WHERE entity_id = $1)`, deployment)
	e.exec(t, `DELETE FROM ingresses WHERE entity_id = $1`, deployment)
	e.deleteDeployments(t, e.store, only, only)
	if got := e.left(t, ids); len(got) != 0 {
		t.Fatalf("rows left: %v", got)
	}
}

// failed records a failure of the phase on the purging project, as the loop does.
func (e storeProjectEnv) failed(t *testing.T, project uuid.UUID, phase string) {
	t.Helper()
	err := pgx.BeginFunc(e.ctx, e.pool, func(tx pgx.Tx) error {
		return history.New().Record(e.ctx, tx, history.Changes{Failures: []history.Failure{{
			Target: entity.NewID[entity.ProjectKind](project).Runtime(), State: lifecycle.StatePurging, Phase: phase,
		}}})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// phaseRows reads the state records of the project, oldest first.
func (e storeProjectEnv) phaseRows(t *testing.T, project uuid.UUID) []string {
	t.Helper()
	return e.lines(t, `SELECT result || ' ' || from_state || '>' || to_state || ' ' || phase FROM transition_history
		WHERE target_id = $1 AND category = 'state' ORDER BY created_at, id`, project)
}

func TestTheActionsOfAProjectCompleteAPhaseThatFailed(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)
	s := e.batchOfTwo(t)
	for _, c := range []struct {
		phase string
		run   func(context.Context, []entity.ProjectID) ([]entity.ProjectID, error)
	}{
		{"delete_deployments", s.DeleteDeployments},
		{"request_children", s.RequestChildren},
		{"delete_sessions", s.DeleteSessions},
	} {
		failed, clean := e.project(t, true), e.project(t, true)
		for _, p := range []uuid.UUID{failed, clean} {
			// More than one batch.
			for range 3 {
				e.released(t, p, true)
			}
			e.session(t, p, nil)
		}
		e.failed(t, failed, c.phase)
		ids := []entity.ProjectID{entity.NewID[entity.ProjectKind](failed), entity.NewID[entity.ProjectKind](clean)}
		// The second run changes nothing and writes no other row.
		for range 2 {
			if _, err := c.run(e.ctx, ids); err != nil {
				t.Fatalf("%s: %v", c.phase, err)
			}
		}
		want := []string{"failure purging>purging " + c.phase, "success purging>purging " + c.phase}
		if got := e.phaseRows(t, failed); !slices.Equal(got, want) {
			t.Errorf("records = %v, want %v", got, want)
		}
		if got := e.phaseRows(t, clean); len(got) != 0 {
			t.Errorf("%s: records of a project that never failed = %v", c.phase, got)
		}
	}
}

// failingDeployments fails the termination of one deployment.
type failingDeployments struct {
	workerproject.Deployments
	fail uuid.UUID
}

func (d failingDeployments) Terminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) error {
	if id.UUID() == d.fail {
		return errors.New("refused")
	}
	return d.Deployments.Terminate(ctx, tx, id)
}

// wakesProject runs call, which has to fail, and waits for the wake of the project Machine.
func (e storeProjectEnv) wakesProject(t *testing.T, call func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `LISTEN `+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	if err := call(ctx); err == nil {
		t.Fatal("the call succeeded")
	}
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n.Payload == "project" {
			return
		}
	}
}

func TestACallThatFailsAfterACommitWakesTheProjects(t *testing.T) {
	t.Parallel()
	e := newStoreProjectEnv(t)

	first, second := e.project(t, true), e.project(t, true)
	e.released(t, first, true)
	e.released(t, second, true)
	e.exec(t, `CREATE FUNCTION refuse_delete() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''refused''; END'`)
	e.exec(t, fmt.Sprintf(`CREATE TRIGGER refuse_delete BEFORE DELETE ON deployments FOR EACH ROW
		WHEN (OLD.project_id = '%s') EXECUTE FUNCTION refuse_delete()`, second))
	e.wakesProject(t, func(ctx context.Context) error {
		_, err := e.store.DeleteDeployments(ctx, []entity.ProjectID{
			entity.NewID[entity.ProjectKind](first), entity.NewID[entity.ProjectKind](second)})
		return err
	})

	first, second = e.project(t, true), e.project(t, true)
	e.session(t, first, nil)
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerproject.New(workerproject.Deps{
		Pool: e.pool, Wake: storeNotifier(t, e.pool), Sessions: workersession.NewReplicaSessions(),
		Deployments: failingDeployments{Deployments: deployments, fail: e.deployment(t, second)},
	}, workerproject.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e.wakesProject(t, func(ctx context.Context) error {
		_, err := s.RequestChildren(ctx, []entity.ProjectID{
			entity.NewID[entity.ProjectKind](first), entity.NewID[entity.ProjectKind](second)})
		return err
	})
}
