package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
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
	e := observedEnv{harness: h, d: h.newDeployed(deployment.StrategyRolling, `{}`, 0)}
	h.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, e.d.id, replicas)
	e.environment = h.scan(`INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, "e"+tail())
	e.agent = h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture, execution_environment_id) VALUES ($1, $2, '1', 'x86_64', $3) RETURNING id`,
		"agent-"+tail(), h.rg, e.environment)
	h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, id, 2 FROM resource_slot_types WHERE slot_name = 'cpu'`, e.d.current)
	h.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('replica_group_runtime', $1::text, 'replica_group', $1::uuid, 'applied', now(),
			jsonb_build_object('execution_environment_id', $2::text, 'applying_at', now() - interval '1 hour'))`, e.d.group, e.environment.String())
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
	if n := e.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'health_check' AND target_type = 'replica' AND observed_state = 'healthy'`); n != 1 {
		t.Fatalf("%d healthy replicas, want 1", n)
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
	if err := e.store.RecordGroupDeletion(e.ctx, entity.NewID[deployment.ReplicaGroupKind](e.d.group), true); err != nil {
		t.Fatal(err)
	}
	e.wantUsed("0")
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminated' AND terminated_at IS NOT NULL`, e.d.id); n != 1 {
		t.Fatalf("%d ended replicas, want 1", n)
	}
}
