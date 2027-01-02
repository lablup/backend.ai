package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/container"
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
// the resource group of the harness. The environment accepted the apply of the revision with the
// replica number of the deployment.
func onEnvironment(h *harness, d deployed) observedEnv {
	h.t.Helper()
	e := observedEnv{harness: h, d: d}
	e.environment = h.scan(`INSERT INTO execution_environments (name, kind) VALUES ($1, 'fake') RETURNING id`, "e"+tail())
	e.agent = h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture, execution_environment_id) VALUES ($1, $2, '1', 'x86_64', $3) RETURNING id`,
		"agent-"+tail(), h.rg, e.environment)
	h.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		SELECT 'replica_group_runtime', $1::text, 'replica_group', $1::uuid, 'applied', now(),
			jsonb_build_object('execution_environment_id', $2::text, 'applying_at', now() - interval '1 hour',
				'applied', jsonb_build_object('target', $3::text, 'replicas', replica_count, 'approved', replica_count,
					'max_surge', 0, 'max_unavailable', 1, 'at', now() - interval '1 hour'))
		FROM deployments WHERE id = $4`, d.group, e.environment.String(), d.current.String(), d.id)
	return e
}

func (e observedEnv) replica(id string, state replicagroup.ReplicaState) replicagroup.ReplicaReport {
	started := time.Now().Add(-time.Minute)
	return replicagroup.ReplicaReport{
		ID: id, Revision: entity.NewFieldID[deploymententity.RevisionKind](e.d.current), State: state,
		Agent: entity.NewID[entity.AgentKind](e.agent), StartedAt: &started,
	}
}

// observe records one report of the group, as the passes of the job over the wait do: a
// replica the report does not have ends.
func (e observedEnv) observe(replicas ...replicagroup.ReplicaReport) {
	e.t.Helper()
	group := e.asked()
	report := replicagroup.ReplicaGroupReport{Group: group.ID, Absent: len(replicas) == 0, Replicas: replicas}
	result := e.record(group, report)
	if len(result.Missing) == 0 {
		return
	}
	group.Gone = map[string]time.Time{}
	for _, id := range result.Missing {
		group.Gone[id] = group.At
	}
	e.record(group, report)
}

// asked is the group of the deployment as the job asks about it.
func (e observedEnv) asked() deployment.ObservedGroup {
	e.t.Helper()
	groups, err := e.store.ObservableGroups(e.ctx, deployment.ReplicaGroupID{}, 10)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, g := range groups {
		if g.ID.UUID() == e.d.group {
			g.EndedWindow = 24 * time.Hour
			return g
		}
	}
	e.t.Fatalf("ObservableGroups = %v; want the marked group %s", groups, e.d.group)
	return deployment.ObservedGroup{}
}

func (e observedEnv) record(group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) deployment.ObservationResult {
	e.t.Helper()
	result, err := e.store.RecordObservation(e.ctx, group, report)
	if err != nil {
		e.t.Fatal(err)
	}
	return result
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
	t.Parallel()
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

func TestAnEndedReplicaThatIsStillReportedIsNotAddedAgain(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady), e.replica("c", replicagroup.ReplicaReady))
	e.observe(e.replica("d", replicagroup.ReplicaReady))
	e.observe(e.replica("d", replicagroup.ReplicaReady), e.replica("a", replicagroup.ReplicaReady))
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != 4 {
		t.Fatalf("%d replicas, want 4", n)
	}
	if got := e.stateOf("a"); got != "terminated/inactive" {
		t.Fatalf("a = %s", got)
	}
}

func TestAFailedObservationAndAnUnknownReplicaChangeNothing(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	group := e.asked()
	e.exec(`UPDATE deployments SET desired_state = 'terminated', force_requested_at = now() WHERE id = $1`, e.d.id)
	e.settle(false, func() bool { return e.depState(e.d.id) == "terminated" })
	e.wantUsed("0")
	// The answer to a question asked before the termination arrives after it.
	late := replicagroup.ReplicaGroupReport{Group: group.ID, Replicas: []replicagroup.ReplicaReport{
		e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)}}
	e.record(group, late)
	e.wantUsed("0")
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND (state <> 'terminated' OR terminated_at IS NULL)`, e.d.id); n != 0 {
		t.Fatalf("%d replicas came back or have no end time", n)
	}
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != 1 {
		t.Fatalf("%d replicas, want 1", n)
	}
}

func TestTheFirstDeploymentOfAGroupAnEnvironmentRunsBecomesReady(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 2)
	a, b := e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)
	e.settle(false, func() bool {
		e.observe(a, b)
		return e.depState(e.d.id) == "ready"
	})
	e.wantUsed("4")
}

func TestAnEndedReplicaIsKeptUntilItsUsageIsRecordedAndThenDeleted(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	e.exec(`UPDATE runtime_objects SET observed = observed || jsonb_build_object('applying_at', now())
		WHERE external_kind = 'replica_group_runtime'`)
	group := e.asked()
	group.AbsentWait, group.Gone = time.Minute, map[string]time.Time{"a": group.At}
	e.record(group, replicagroup.ReplicaGroupReport{Group: group.ID, Absent: true})
	e.wantUsed("2")
	if got := e.stateOf("a"); got != "running/active" {
		t.Fatalf("a = %s", got)
	}
}

func TestAReplicaMissingFromOneReportStays(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	group := e.asked()
	result := e.record(group, replicagroup.ReplicaGroupReport{Group: group.ID, Absent: true})
	if len(result.Missing) != 1 || result.Missing[0] != "a" {
		t.Fatalf("missing = %v, want a", result.Missing)
	}
	e.wantUsed("2")
	if got := e.stateOf("a"); got != "running/active" {
		t.Fatalf("a = %s", got)
	}
}

func TestAnEndedReplicaWithNoRecordIsAddedOnlyWhenItEndedLately(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	now := time.Now()
	for id, ended := range map[string]*time.Time{"old": new(now.Add(-25 * time.Hour)), "unknown": nil, "late": new(now.Add(-time.Hour))} {
		r := e.replica(id, replicagroup.ReplicaTerminated)
		r.EndedAt = ended
		group := e.asked()
		e.record(group, replicagroup.ReplicaGroupReport{Group: group.ID, Replicas: []replicagroup.ReplicaReport{r}})
	}
	if got := e.text(`SELECT COALESCE(string_agg(runtime_id, ','), '') FROM replicas WHERE deployment_id = $1`, e.d.id); got != "late" {
		t.Fatalf("recorded %q, want late", got)
	}
}

func TestTheEndOfAReplicaIsTheReportedOneAndNotBeforeItsRecordedUsage(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 2)
	a, b := e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)
	e.observe(a, b)
	e.exec(`UPDATE replicas SET last_observed_at = '2027-01-01T00:00:00Z' WHERE runtime_id = 'b'`)
	ended := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	a.State, b.State, a.EndedAt, b.EndedAt = replicagroup.ReplicaTerminated, replicagroup.ReplicaTerminated, &ended, &ended
	e.observe(a, b)
	for id, want := range map[string]time.Time{"a": ended, "b": time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if n := e.count(`SELECT count(*) FROM replicas WHERE runtime_id = $1 AND terminated_at = $2`, id, want); n != 1 {
			t.Fatalf("%s did not end at %s", id, want)
		}
	}
}

func TestAGPUReplicaIsCountedOnceWithTheDevicesItGot(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.exec(`UPDATE deployment_revisions SET cuda_devices = 2 WHERE id = $1`, e.d.current)
	for name, memory := range map[string]int{"whole": 1000, "shared": 2000} {
		e.exec(`INSERT INTO agent_devices (agent_id, driver, pool, device_name, memory, shareable) VALUES ($1, 'gpu', 'p', $2, $3, $4)`,
			e.agent, name, memory, name == "shared")
	}
	a := e.replica("a", replicagroup.ReplicaReady)
	e.observe(a)
	e.observe(a)
	if n := e.count(`SELECT count(*) FROM resource_allocations`); n != 0 {
		t.Fatalf("%d allocations before the devices are known", n)
	}
	share := int64(500)
	a.Allocation = &container.Allocation{Devices: []container.AllocatedDevice{
		{Driver: "gpu", Pool: "p", Name: "whole"}, {Driver: "gpu", Pool: "p", Name: "shared", SharedMemory: &share}}}
	e.observe(a)
	e.observe(a)
	if got := e.text(`SELECT string_agg(d.device_name || '=' || k.memory::bigint, ',' ORDER BY d.device_name)
		FROM kernel_devices k JOIN agent_devices d ON d.id = k.agent_device_id`); got != "shared=500,whole=1000" {
		t.Fatalf("devices = %s", got)
	}
	if got := e.text(`SELECT a.used::bigint::text FROM agent_resources a JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
		WHERE a.agent_id = $1 AND t.slot_name = 'cuda.mem'`, e.agent); got != "1500" {
		t.Fatalf("cuda.mem = %s", got)
	}
}

func TestAFirstDeploymentWithNoReplicaBecomesReady(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 0)
	e.settle(false, func() bool { return e.depState(e.d.id) == "ready" })
}

func TestAFirstDeploymentWhoseGroupHoldsTheRevisionBecomesReady(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
				if _, err := h.store.RecordObservation(h.ctx, group, report); err != nil {
					t.Fatal(err)
				}
			}
		}
		w.pass(t)
		return w.componentText(t, id, "api", "c.ready_at IS NOT NULL") == "true" &&
			w.componentText(t, id, "web", "c.ready_at IS NOT NULL") == "true"
	})
}

func TestALateReportAfterTheMarkIsRemovedRecordsNothing(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.observe(e.replica("a", replicagroup.ReplicaReady))
	group := e.asked()
	state := func() string { return e.text(`SELECT state FROM replica_groups WHERE id = $1`, e.d.group) }
	e.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, e.d.id)
	e.settle(false, func() bool { return state() == "terminating" })
	due, err := e.store.DueGroupDeletions(e.ctx, time.Minute, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("DueGroupDeletions = %v, %v; want the ending group", due, err)
	}
	if err := e.store.RecordGroupDeletion(e.ctx, due[0], deployment.GroupDeletionGone); err != nil {
		t.Fatal(err)
	}
	e.record(group, replicagroup.ReplicaGroupReport{Group: group.ID, Replicas: []replicagroup.ReplicaReport{
		e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)}})
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, e.d.id); n != 1 {
		t.Fatalf("%d replicas, want 1", n)
	}
	e.wantUsed("0")
	e.settle(false, func() bool { return state() == "terminated" })
}

// A report asked before the one kept does not bring back a replica, also one of an earlier worker
// process whose successor found nothing changed.
func TestAnOlderReportDoesNotReplaceTheReportedReplicas(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 2)
	a, b := e.replica("a", replicagroup.ReplicaReady), e.replica("b", replicagroup.ReplicaReady)
	both := func(g deployment.ObservedGroup) replicagroup.ReplicaGroupReport {
		return replicagroup.ReplicaGroupReport{Group: g.ID, Replicas: []replicagroup.ReplicaReport{a, b}}
	}
	one := func(g deployment.ObservedGroup) replicagroup.ReplicaGroupReport {
		return replicagroup.ReplicaGroupReport{Group: g.ID, Replicas: []replicagroup.ReplicaReport{a}}
	}
	const reported = `SELECT observed->>'reported' FROM runtime_objects WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`
	older := e.asked()
	newer := e.asked()
	e.record(newer, one(newer))
	e.record(older, both(older))
	if got := e.text(reported, e.d.group.String()); got != `["a"]` {
		t.Fatalf("reported = %s after an older report", got)
	}

	stale := e.asked()
	successor, err := workerdeployment.New(e.pool, e.wake, workerdeployment.Collaborators{Sessions: fakeSessions{}}, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The successor finds the same replicas and still marks when it asked.
	latest := e.asked()
	if _, err := successor.RecordObservation(e.ctx, latest, one(latest)); err != nil {
		t.Fatal(err)
	}
	e.record(stale, both(stale))
	if got := e.text(reported, e.d.group.String()); got != `["a"]` {
		t.Errorf("reported = %s after a report of the earlier process", got)
	}
}

// A rejection of a group that left the state of its apply while it was deleted still applies it
// again.
func TestAWithdrawnGroupThatChangedItsStateIsAppliedAgain(t *testing.T) {
	t.Parallel()
	e := newObservedEnv(t, 1)
	e.exec(`UPDATE replica_groups SET state = 'deploying' WHERE id = $1`, e.d.group)
	const applying = `SELECT ((observed->>'applying_at')::timestamptz > now() - interval '1 minute')::text FROM runtime_objects
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`
	group := e.asked()
	if _, err := e.store.RecordApplies(e.ctx, deployment.GroupReady, []deployment.GroupApplyResult{{
		Apply: deployment.GroupApply{Spec: replicagroup.ReplicaGroupSpec{Group: group.ID}},
		Code:  deployment.CodeGroupRejected, Withdrawn: true,
	}}); err != nil {
		t.Fatal(err)
	}
	if got := e.text(applying, e.d.group.String()); got != "true" {
		t.Errorf("applied again = %s, want true", got)
	}
}
