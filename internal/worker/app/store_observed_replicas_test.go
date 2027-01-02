package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerretention "github.com/lablup/backend.ai/internal/store/worker/retention"
)

// observedEnv is a deployment whose replica group an execution environment runs.
type observedEnv struct {
	*harness
	d                  deployed
	environment, agent uuid.UUID
}

func newObservedEnv(t *testing.T, replicas int) observedEnv {
	t.Helper()
	h := newHarness(t)
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, d.id, replicas)
	h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, id, 2 FROM resource_slot_types WHERE slot_name = 'cpu'`, d.current)
	return onEnvironment(h, d)
}

// onEnvironment puts the replica group of the deployment on a new environment with one agent of
// the resource group of the harness.
func onEnvironment(h *harness, d deployed) observedEnv {
	h.t.Helper()
	e := observedEnv{harness: h, d: d}
	e.environment = h.scan(`INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, "e"+tail())
	e.agent = h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture, execution_environment_id) VALUES ($1, $2, '1', 'x86_64', $3) RETURNING id`,
		"agent-"+tail(), h.rg, e.environment)
	h.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('replica_group_runtime', $1::text, 'replica_group', $1::uuid, 'applied', now(),
			jsonb_build_object('execution_environment_id', $2::text, 'applying_at', now() - interval '1 hour'))`, d.group, e.environment.String())
	return e
}

func (e observedEnv) replica(id string, state replicagroup.ReplicaState) replicagroup.ReplicaReport {
	started := time.Now().Add(-time.Minute)
	return replicagroup.ReplicaReport{
		ID: id, Revision: entity.NewFieldID[deploymententity.RevisionKind](e.d.current), State: state,
		Agent: entity.NewID[entity.AgentKind](e.agent), StartedAt: &started,
	}
}

// observe records one report of the group, as a pass of the job does.
func (e observedEnv) observe(replicas ...replicagroup.ReplicaReport) {
	e.t.Helper()
	groups, err := e.store.ObservableGroups(e.ctx, deployment.ReplicaGroupID{}, 10)
	if err != nil || len(groups) != 1 {
		e.t.Fatalf("ObservableGroups = %v, %v; want the marked group", groups, err)
	}
	report := replicagroup.ReplicaGroupReport{Group: groups[0].ID, Absent: len(replicas) == 0, Replicas: replicas}
	if err := e.store.RecordObservation(e.ctx, groups[0], report); err != nil {
		e.t.Fatal(err)
	}
}

func (e observedEnv) stateOf(runtimeID string) string {
	return e.text(`SELECT state || '/' || traffic FROM replicas WHERE replica_group_id = $1 AND runtime_id = $2`, e.d.group, runtimeID)
}

func (e observedEnv) used() string {
	return e.text(`SELECT COALESCE(sum(used), 0)::bigint::text FROM agent_resources WHERE agent_id = $1`, e.agent)
}

func (e observedEnv) wantUsed(want string) {
	e.t.Helper()
	if got := e.used(); got != want {
		e.t.Fatalf("used = %s, want %s", got, want)
	}
}

func TestAReplicaMadeAgainIsANewRowAndCountedOnce(t *testing.T) {
	e := newObservedEnv(t, 1)
	for range 2 {
		e.observe(e.replica("a", replicagroup.ReplicaReady))
		e.wantUsed("2")
	}
	if got := e.stateOf("a"); got != "running/active" {
		t.Fatalf("a = %s", got)
	}
	e.observe(e.replica("b", replicagroup.ReplicaReady))
	e.wantUsed("2")
	if a, b := e.stateOf("a"), e.stateOf("b"); a != "terminated/inactive" || b != "running/active" {
		t.Fatalf("a = %s, b = %s", a, b)
	}
	if n := e.count(`SELECT count(*) FROM replicas WHERE runtime_id = 'a' AND terminated_at IS NOT NULL`); n != 1 {
		t.Fatal("no end time")
	}
}

func TestAFailedObservationAndAnUnknownReplicaChangeNothing(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.observe(e.replica("a", replicagroup.ReplicaUnknown))
	if got := e.stateOf("a"); got != "running/active" {
		t.Fatalf("a = %s after unknown", got)
	}
	// A terminating replica does not run again.
	e.observe(e.replica("a", replicagroup.ReplicaTerminating))
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	if got := e.stateOf("a"); got != "terminating/inactive" {
		t.Fatalf("a = %s", got)
	}
	// The steps of the session replicas leave it.
	e.round(false)
	if got := e.stateOf("a"); got != "terminating/inactive" {
		t.Fatalf("a = %s after the steps", got)
	}
	e.wantUsed("2")
}

func TestAForcedTerminationFreesAndALateObservationDoesNotUndoIt(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	groups, err := e.store.ObservableGroups(e.ctx, deployment.ReplicaGroupID{}, 10)
	if err != nil || len(groups) != 1 {
		t.Fatalf("ObservableGroups = %v, %v; want the marked group", groups, err)
	}
	e.exec(`UPDATE deployments SET desired_state = 'terminated', force_requested_at = now() WHERE id = $1`, e.d.id)
	e.settle(false, func() bool { return e.depState(e.d.id) == "terminated" })
	e.wantUsed("0")
	// The answer to a question asked before the termination arrives after it.
	late := replicagroup.ReplicaGroupReport{Group: groups[0].ID, Replicas: []replicagroup.ReplicaReport{
		e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)}}
	if err := e.store.RecordObservation(e.ctx, groups[0], late); err != nil {
		t.Fatal(err)
	}
	e.wantUsed("0")
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND (state <> 'terminated' OR terminated_at IS NULL)`, e.d.id); n != 0 {
		t.Fatalf("%d replicas came back or have no end time", n)
	}
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != 1 {
		t.Fatalf("%d replicas, want 1", n)
	}
}

func TestTheFirstDeploymentOfAGroupAnEnvironmentRunsBecomesReady(t *testing.T) {
	e := newObservedEnv(t, 2)
	a, b := e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)
	e.settle(false, func() bool {
		e.observe(a, b)
		return e.depState(e.d.id) == "ready"
	})
	e.wantUsed("4")
}

func TestAnEndedReplicaIsKeptUntilItsUsageIsRecordedAndThenDeleted(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.observe()
	e.wantUsed("0")
	setPolicy(t, e.pool, policySpec{category: "sessions", days: 30, enabled: true})
	store, err := workerretention.New(e.pool)
	if err != nil {
		t.Fatal(err)
	}
	policies, err := store.Enabled(t.Context())
	if err != nil || len(policies) != 1 {
		t.Fatalf("Enabled() = %v, %v", policies, err)
	}
	sweep := func(want int) {
		t.Helper()
		if _, err := store.Delete(t.Context(), policies[0], 100); err != nil {
			t.Fatal(err)
		}
		if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != want {
			t.Fatalf("%d replicas, want %d", n, want)
		}
	}
	// Past the retention period, with usage not recorded within the lookback.
	e.exec(`UPDATE scheduling_profiles SET fair_share_lookback_days = 90`)
	e.exec(`UPDATE replicas SET started_at = now() - interval '61 days', terminated_at = now() - interval '60 days' WHERE deployment_id = $1`, e.d.id)
	sweep(1)
	e.exec(`UPDATE replicas SET last_observed_at = terminated_at WHERE deployment_id = $1`, e.d.id)
	sweep(0)
}

func TestTheConfirmedDeletionOfAGroupEndsItsReplicas(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.exec(`UPDATE replica_groups SET state = 'terminated' WHERE id = $1`, e.d.group)
	due, err := e.store.DueGroupDeletions(e.ctx, time.Minute, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("DueGroupDeletions = %v, %v; want the ended group", due, err)
	}
	if err := e.store.RecordGroupDeletion(e.ctx, due[0], deployment.GroupDeletionGone); err != nil {
		t.Fatal(err)
	}
	e.wantUsed("0")
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminated' AND terminated_at IS NOT NULL`, e.d.id); n != 1 {
		t.Fatalf("%d ended replicas, want 1", n)
	}
}

func TestTheGroupOfADeletedEnvironmentEndsItsReplicas(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.exec(`UPDATE runtime_objects SET observed = observed || jsonb_build_object('execution_environment_id', uuid_generate_v7()::text)
		WHERE external_kind = 'replica_group_runtime'`)
	if _, err := e.store.DueGroupDeletions(e.ctx, time.Minute, 10); err != nil {
		t.Fatal(err)
	}
	e.wantUsed("0")
	if got := e.stateOf("a"); got != "terminated/inactive" {
		t.Fatalf("a = %s", got)
	}
	if n := e.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'replica_group_runtime'`); n != 0 {
		t.Fatalf("%d marks, want none", n)
	}
}

func TestTheHealthOfAReplicaIsItsReadinessOnlyWithAHealthCheck(t *testing.T) {
	const health = `SELECT COALESCE((SELECT o.observed_state FROM runtime_objects o JOIN replicas r ON o.external_id = r.id::text
		WHERE o.external_kind = 'health_check' AND r.runtime_id = 'a'), '')`
	for name, checked := range map[string]bool{"with a health check": true, "with none": false} {
		t.Run(name, func(t *testing.T) {
			e := newObservedEnv(t, 1)
			if checked {
				e.exec(`UPDATE deployment_revisions SET health_check_port = 8000, health_check_path = '/health', health_check_interval = 1,
					health_check_max_retries = 1, health_check_initial_delay = 0, health_check_max_wait_time = 60,
					health_check_expected_status_code = 200 WHERE id = $1`, e.d.current)
			}
			for _, step := range []struct {
				state replicagroup.ReplicaState
				want  string
			}{{replicagroup.ReplicaPending, ""}, {replicagroup.ReplicaRunning, "unhealthy"}, {replicagroup.ReplicaReady, "healthy"}} {
				e.observe(e.replica("a", step.state))
				want := step.want
				if !checked {
					want = ""
				}
				if got := e.text(health); got != want {
					t.Fatalf("health of a %s replica = %q, want %q", step.state, got, want)
				}
			}
		})
	}
}

func TestAReplicaOfAMissingRevisionEndsAndIsNotAdded(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	other := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	a, b := e.replica("a", replicagroup.ReplicaTerminated), e.replica("b", replicagroup.ReplicaReady)
	a.Revision, b.Revision = other, other
	e.observe(a, b)
	e.wantUsed("0")
	if got := e.stateOf("a"); got != "terminated/inactive" {
		t.Fatalf("a = %s", got)
	}
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != 1 {
		t.Fatalf("%d replicas, want 1", n)
	}
}

func TestAnAbsentGroupRightAfterAnApplyChangesNothing(t *testing.T) {
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.exec(`UPDATE runtime_objects SET observed = observed || jsonb_build_object('applying_at', now())
		WHERE external_kind = 'replica_group_runtime'`)
	groups, err := e.store.ObservableGroups(e.ctx, deployment.ReplicaGroupID{}, 10)
	if err != nil || len(groups) != 1 {
		t.Fatalf("ObservableGroups = %v, %v; want the marked group", groups, err)
	}
	groups[0].AbsentWait = time.Minute
	if err := e.store.RecordObservation(e.ctx, groups[0], replicagroup.ReplicaGroupReport{Group: groups[0].ID, Absent: true}); err != nil {
		t.Fatal(err)
	}
	e.wantUsed("2")
	if got := e.stateOf("a"); got != "running/active" {
		t.Fatalf("a = %s", got)
	}
}

func TestAFirstDeploymentWithNoReplicaBecomesReady(t *testing.T) {
	e := newObservedEnv(t, 0)
	e.settle(false, func() bool { return e.depState(e.d.id) == "ready" })
}

func TestAFirstDeploymentWhoseGroupHoldsTheRevisionBecomesReady(t *testing.T) {
	e := newObservedEnv(t, 2)
	e.exec(`UPDATE replica_groups SET state = 'deploying', current_revision_id = $2, desired_current_replica_count = 2 WHERE id = $1`, e.d.group, e.d.current)
	e.exec(`UPDATE deployments SET state = 'deploying' WHERE id = $1`, e.d.id)
	a, b := e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)
	e.settle(false, func() bool {
		e.observe(a, b)
		return e.depState(e.d.id) == "ready"
	})
}

func TestTheComponentsOfADeploymentGroupAnEnvironmentRunsBecomeReady(t *testing.T) {
	g := newStoreDeploymentEnv(t)
	w := g.worker(t)
	id := g.createGroup(t, g.GroupOf(t, "svc", g.PlainComponent(t, "api", nil), g.PlainComponent(t, "web", nil)), nil).ID
	w.pass(t)

	h := harnessOn(t, g.Pool, workerdeployment.Collaborators{Sessions: fakeSessions{}})
	h.rg = g.Group
	var components []observedEnv
	for _, name := range []string{"api", "web"} {
		dep := uuid.MustParse(w.componentText(t, id, name, "d.id"))
		h.exec(`UPDATE deployments SET replica_count = 1 WHERE id = $1`, dep)
		d := deployed{id: dep, group: h.scan(`SELECT primary_replica_group_id FROM deployments WHERE id = $1`, dep),
			current: h.scan(`SELECT target_revision_id FROM deployments WHERE id = $1`, dep)}
		components = append(components, onEnvironment(h, d))
	}
	h.settle(false, func() bool {
		groups, err := h.store.ObservableGroups(h.ctx, deployment.ReplicaGroupID{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range components {
			for _, group := range groups {
				if group.ID.UUID() != e.d.group {
					continue
				}
				report := replicagroup.ReplicaGroupReport{Group: group.ID, Replicas: []replicagroup.ReplicaReport{
					e.replica(e.d.group.String(), replicagroup.ReplicaReady)}}
				if err := h.store.RecordObservation(h.ctx, group, report); err != nil {
					t.Fatal(err)
				}
			}
		}
		w.pass(t)
		return w.componentText(t, id, "api", "c.ready_at IS NOT NULL") == "true" &&
			w.componentText(t, id, "web", "c.ready_at IS NOT NULL") == "true"
	})
}
