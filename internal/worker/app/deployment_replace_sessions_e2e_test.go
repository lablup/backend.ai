package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/environment"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
	observedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/observedreplicagroup"
)

// replacing is a ready deployment of n serving sessions in an environment that places its
// replicas, with a limit of n cpus on its project.
type replacing struct {
	*envHarness
	d        deployed
	n        int
	observed *observedreplicagroupjob.Job
	// missingWait is how long the observation waits for a replica gone from the reports.
	missingWait time.Duration
}

func newReplacing(t *testing.T, n int, settings string) *replacing {
	t.Helper()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.newDeployed(deployment.StrategyRolling, settings, n)
	e.complete(d.current)
	e.limitCPU(n)
	r := &replacing{envHarness: e, d: d, n: n, missingWait: time.Nanosecond}
	r.restart()
	return r
}

// restart replaces the store, the Machine of the replica groups and the observation job, as a
// worker that starts again does.
func (r *replacing) restart() {
	r.t.Helper()
	sessions := workersession.NewReplicaSessions()
	contents, err := workersession.NewReplicaContents(sessions, testSecrets(r.t))
	if err != nil {
		r.t.Fatal(err)
	}
	store, err := workerdeployment.New(r.pool, r.wake, workerdeployment.Collaborators{Sessions: sessions, Contents: contents, Environments: r.reg}, workerdeployment.Options{ApplyCallTimeout: time.Nanosecond})
	if err != nil {
		r.t.Fatal(err)
	}
	router := environment.NewReplicaGroupRouter(r.reg)
	machine, err := replicagroupmachine.New(store)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := machine.RunEnvironments(store, router, replicagroupmachine.Options{}); err != nil {
		r.t.Fatal(err)
	}
	if err := machine.RunReplacements(store); err != nil {
		r.t.Fatal(err)
	}
	r.steps[1] = func() { runMachine(r.harness, machine) }
	r.observed, err = observedreplicagroupjob.New(observedreplicagroupjob.Deps{
		Store: store, Groups: router, Runtimes: r.reg, Clock: reconcile.SystemClock{},
	}, observedreplicagroupjob.Options{MissingWait: r.missingWait})
	if err != nil {
		r.t.Fatal(err)
	}
}

// pass runs the Machines once and plays the label writes, the ends of the sessions and, with
// ready, the environment that gets its replicas ready.
func (r *replacing) pass(ready bool) {
	r.t.Helper()
	r.round(true)
	r.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		SELECT 'traffic_label', p.id::text, 'replica', p.id, 'not_receiving', now() - interval '1 hour', '{}' FROM replicas p
		WHERE p.deployment_id = $1 AND p.state = 'terminating' AND p.runtime_id IS NULL
		ON CONFLICT DO NOTHING`, r.d.id)
	r.exec(`UPDATE sessions SET state = 'terminated', state_changed_at = now(), terminated_at = now() WHERE desired_state = 'terminated'
		AND replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, r.d.id)
	if ready {
		r.groups.Settle()
	}
	if err := r.observed.Once(r.ctx); err != nil {
		r.t.Fatal(err)
	}
}

func (r *replacing) unfinishedSessions() int {
	return r.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND runtime_id IS NULL AND state <> 'terminated'`, r.d.id)
}

func (r *replacing) serving() int {
	return r.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'running' AND traffic = 'active'`, r.d.id)
}

// untilReady passes until a replica of the environment is ready.
func (r *replacing) untilReady() {
	r.t.Helper()
	for range 20 {
		if r.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND runtime_id IS NOT NULL AND state = 'running' AND traffic = 'active'`, r.d.group) > 0 {
			return
		}
		r.pass(true)
	}
	r.t.Fatal("no replica of the environment got ready")
}

// usage is what the project holds of the limit of sessions.
func (r *replacing) usage() int {
	r.t.Helper()
	project := entity.NewID[entity.ProjectKind](r.proj)
	total, err := replicausage.New().Total(r.ctx, r.pool, replicausage.Filter{Project: &project})
	if err != nil {
		r.t.Fatal(err)
	}
	return int(total.Replicas) + r.count(`SELECT count(*) FROM sessions WHERE project_id = $1 AND state NOT IN ('pending', 'terminated', 'cancelled')`, r.proj)
}

// replace passes until no session is left and the environment runs want replicas, checking the
// serving number and the usage on the way.
func (r *replacing) replace(want, floor int) {
	r.t.Helper()
	for range 60 {
		r.pass(true)
		if got := r.serving(); got < floor {
			r.t.Fatalf("%d replicas serve, less than %d", got, floor)
		}
		if got := r.usage(); got > r.n {
			r.t.Fatalf("usage = %d, more than %d", got, r.n)
		}
		if r.unfinishedSessions() == 0 && r.number(r.d.group) == want && r.serving() == want {
			return
		}
	}
	r.t.Fatalf("not replaced: sessions = %d, number = %d, serving = %d", r.unfinishedSessions(), r.number(r.d.group), r.serving())
}

const (
	surgeOne       = `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`
	unavailableOne = `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`
)

func TestTheSessionsOfAReplicaGroupAreReplaced(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		settings string
		floor    int
	}{
		"surge":       {settings: surgeOne, floor: 3},
		"unavailable": {settings: unavailableOne, floor: 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newReplacing(t, 3, tc.settings)
			r.replace(3, tc.floor)
			if r.approved(r.d.group) != 3 || r.marks(r.d.group) != 1 {
				t.Errorf("approved = %d, marks = %d", r.approved(r.d.group), r.marks(r.d.group))
			}
		})
	}
}

func TestSessionsStayWhileTheNewReplicasAreNotReady(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	for range 5 {
		r.pass(false)
	}
	if r.unfinishedSessions() != 3 || r.number(r.d.group) != 1 {
		t.Fatalf("sessions = %d, number = %d, want 3 and 1", r.unfinishedSessions(), r.number(r.d.group))
	}
	if got := r.usage(); got != 3 {
		t.Errorf("usage = %d, want 3", got)
	}
}

func TestAChangeOfTheNumberAndARestartEndAtTheNumber(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"down": 1, "none": 0} {
		t.Run(name, func(t *testing.T) {
			r := newReplacing(t, 3, surgeOne)
			r.pass(true)
			r.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, r.d.id, want)
			r.restart()
			// The smaller of the old and the new number.
			r.replace(want, want)
		})
	}
}

func TestARejectedReplicaGroupKeepsItsSessions(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.groups.reply = replicagroup.Reply{Rejected: true, Code: "refused", Message: "no room"}
	r.settle(true, func() bool { return r.failures(r.d.group, "refused") > 0 })
	if r.marks(r.d.group) != 0 || r.approved(r.d.group) != 0 || r.unfinishedSessions() != 3 {
		t.Fatalf("marks = %d, approved = %d, sessions = %d", r.marks(r.d.group), r.approved(r.d.group), r.unfinishedSessions())
	}
	r.exec(`UPDATE sessions SET state = 'terminated', state_changed_at = now(), terminated_at = now() WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, r.d.id)
	// The end of the sessions is recorded as a failed scale; the session path makes them again
	// after its backoff.
	r.rounds(1)
	r.expire(r.d.group)
	r.settle(true, func() bool {
		return r.count(`SELECT count(*) FROM sessions WHERE state = 'running' AND replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, r.d.id) == 3
	})
}

func TestAReplicaGroupNoEnvironmentRunsKeepsScalingItsSessions(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		change string
		code   string
	}{
		"designated agents": {
			change: `INSERT INTO agent_deployment_relations (agent_id, deployment_id) SELECT uuid_generate_v7(), deployment_id FROM deployment_revisions WHERE id = $1`,
			code:   deployment.CodeGroupDesignatedAgents,
		},
		"cluster of two": {change: `UPDATE deployment_revisions SET cluster_size = 2 WHERE id = $1`, code: deployment.CodeGroupCluster},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newReplacing(t, 3, surgeOne)
			r.exec(tc.change, r.d.current)
			r.settle(true, func() bool { return r.failures(r.d.group, tc.code) > 0 })
			r.exec(`UPDATE deployments SET replica_count = 2 WHERE id = $1`, r.d.id)
			r.settle(true, func() bool {
				return r.unfinishedSessions()-r.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND state = 'terminating'`, r.d.id) == 2
			})
			if r.marks(r.d.group) != 0 || len(r.groups.applied) != 0 {
				t.Errorf("marks = %d, applies = %d, want none", r.marks(r.d.group), len(r.groups.applied))
			}
		})
	}
}

func TestARevisionActivatedWhileTheSessionsAreReplaced(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		settings string
		floor    int
		// postponed is whether the new revision waits for the sessions to end.
		postponed bool
	}{
		"no surge":   {settings: unavailableOne, floor: 2, postponed: true},
		"with surge": {settings: surgeOne, floor: 3},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newReplacing(t, 3, tc.settings)
			// Room for the surge of the new revision.
			r.limitCPU(r.n + 1)
			// A new revision waits only while the environment has a ready replica.
			r.untilReady()
			next := r.next(r.d, r.d.current, deployment.StrategyRolling, tc.settings)
			for range 60 {
				r.pass(true)
				if got := r.serving(); got < tc.floor {
					t.Fatalf("%d replicas serve, less than %d", got, tc.floor)
				}
				// The replacement does not end before the sessions did, a terminating one included.
				ended := r.count(`SELECT count(*) FROM replica_groups WHERE id = $1 AND current_revision_id = $2`, r.d.group, next) == 1
				if r.unfinishedSessions() > 0 && ended {
					t.Fatalf("the revision was replaced with %d sessions left", r.unfinishedSessions())
				}
				if r.unfinishedSessions() == 0 {
					break
				}
			}
			r.settle(false, func() bool {
				return r.count(`SELECT count(*) FROM replica_groups WHERE id = $1 AND current_revision_id = $2`, r.d.group, next) == 1 ||
					r.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text AND observed->'applied'->>'target' = $2::text`, r.d.group.String(), next.String()) == 1
			})
			if got := r.failures(r.d.group, deployment.CodeGroupReplacing) > 0; got != tc.postponed {
				t.Errorf("postponed = %t, want %t", got, tc.postponed)
			}
		})
	}
}

func TestSessionsAreMadeAgainAfterAnUnknownAnswer(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.groups.err = errors.New("timeout")
	r.settle(true, func() bool { return r.failures(r.d.group, deployment.CodeGroupUnreached) > 0 })
	r.exec(`UPDATE sessions SET state = 'terminated', state_changed_at = now(), terminated_at = now() WHERE replica_id IN (SELECT id FROM replicas WHERE deployment_id = $1)`, r.d.id)
	r.next(r.d, r.d.current, deployment.StrategyRolling, surgeOne)
	r.settle(true, func() bool {
		return r.count(`SELECT count(*) FROM sessions s JOIN replicas p ON p.id = s.replica_id
			WHERE p.deployment_id = $1 AND s.state = 'running'`, r.d.id) >= 3
	})
}

func TestTheReasonOfAReplicaThatIsNotReadyIsRead(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.pass(false)
	r.pass(false)
	group := []replicagroup.ReplicaGroupID{entity.NewID[replicagroup.ReplicaGroupKind](r.d.group)}
	reports, err := r.groups.Observe(r.ctx, group)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports[0].Replicas) != 1 {
		t.Fatalf("replicas = %d, want 1", len(reports[0].Replicas))
	}
	r.groups.reason = "image pull failed"
	r.pass(false)
	if got := r.text(`SELECT COALESCE(max(reason), '') FROM replicas WHERE replica_group_id = $1 AND runtime_id IS NOT NULL`, r.d.group); got != r.groups.reason {
		t.Errorf("reason = %q", got)
	}
}

// plan plans the apply of the ready group.
func (r *replacing) plan() deployment.GroupApply {
	r.t.Helper()
	got, err := r.store.PlanApplies(r.ctx, deployment.GroupReady, []deployment.ReplicaGroupID{entity.NewID[replicagroup.ReplicaGroupKind](r.d.group)}, nil)
	if err != nil || len(got.Applies) != 1 {
		r.t.Fatalf("plan = %+v, %v, want one apply", got, err)
	}
	return got.Applies[0]
}

func TestALateRejectionLeavesTheMarkOfALaterApply(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	first := r.plan()
	if !first.Withdrawable {
		t.Fatal("the first apply is not withdrawable")
	}
	// An earlier call may still be taken: a rejection within the wait withdraws nothing.
	second := r.plan()
	if second.Withdrawable {
		t.Error("an apply right after an unanswered one is withdrawable")
	}
	ok, err := r.store.Withdrawable(r.ctx, first)
	if err != nil || ok {
		t.Errorf("withdrawable of the first apply = %t, %v, want false", ok, err)
	}
	late := deployment.GroupApplyResult{Apply: first, Code: "refused", Withdrawn: true}
	if _, err := r.store.RecordApplies(r.ctx, deployment.GroupReady, []deployment.GroupApplyResult{late}); err != nil {
		t.Fatal(err)
	}
	if r.marks(r.d.group) != 1 {
		t.Fatal("a late rejection removed the mark of a later apply")
	}
	// Past the wait, twice the call timeout, a rejection withdraws the group.
	r.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{applying_at}', to_jsonb(now() - interval '1 minute'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, r.d.group.String())
	r.expire(r.d.group)
	third := r.plan()
	if !third.Withdrawable {
		t.Fatal("an apply past the wait is not withdrawable")
	}
	rejected := deployment.GroupApplyResult{Apply: third, Code: "refused", Withdrawn: true}
	if _, err := r.store.RecordApplies(r.ctx, deployment.GroupReady, []deployment.GroupApplyResult{rejected}); err != nil {
		t.Fatal(err)
	}
	if r.marks(r.d.group) != 0 {
		t.Error("the mark of the withdrawn group remains")
	}
}

func TestNoSessionEndsOnReadyReplicasUntilAReportPastALoweredNumber(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.pass(true)
	// The store of the default call timeout.
	sessions := workersession.NewReplicaSessions()
	contents, err := workersession.NewReplicaContents(sessions, testSecrets(r.t))
	if err != nil {
		r.t.Fatal(err)
	}
	store, err := workerdeployment.New(r.pool, r.wake, workerdeployment.Collaborators{Sessions: sessions, Contents: contents, Environments: r.reg}, workerdeployment.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The number was lowered a minute ago, and the last report was asked after then.
	shrunk := func(asked string) {
		r.exec(`UPDATE runtime_objects SET observed = observed || jsonb_build_object('shrunk_at', now() - interval '1 minute', 'reported_at', now() - interval '1 minute' + $2::interval)
			WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, r.d.group.String(), asked)
	}
	candidates := func() int {
		got, err := store.ReplaceSessionCandidates(r.ctx, deployment.GroupReady, deployment.Scan[replicagroup.ReplicaGroupKind]{
			Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	// A ready replica of the environment, with no session ended yet.
	r.exec(`UPDATE replicas SET state = 'running', traffic = 'active' WHERE replica_group_id = $1 AND runtime_id IS NOT NULL`, r.d.group)
	shrunk("5 seconds")
	if n := candidates(); n != 0 {
		t.Errorf("candidates with a report asked within the call = %d, want none", n)
	}
	shrunk("20 seconds")
	if n := candidates(); n != 1 {
		t.Errorf("candidates with a report past the call = %d, want 1", n)
	}
}

func TestAReplicaGoneFromTheReportIsNotCountedAtOnce(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.missingWait = time.Hour
	r.restart()
	r.pass(true)
	ready := func() int {
		return r.count(`SELECT count(*) FROM replicas p JOIN runtime_objects m ON m.external_kind = 'replica_group_runtime' AND m.external_id = p.replica_group_id::text
			WHERE p.replica_group_id = $1 AND p.runtime_id IS NOT NULL AND p.state = 'running' AND p.traffic = 'active' AND m.observed->'reported' ? p.runtime_id`, r.d.group)
	}
	if n := ready(); n != 1 {
		t.Fatalf("ready replicas = %d, want 1", n)
	}
	recorded := `SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND runtime_id IS NOT NULL AND state = 'running' AND traffic = 'active'`
	allocated := `SELECT count(*) FROM resource_allocations a JOIN replicas p ON p.id = a.replica_id WHERE p.replica_group_id = $1 AND a.freed_at IS NULL`
	allocations := r.count(allocated, r.d.group)
	// The environment no longer has the group's replicas; the wait of the missing ones runs.
	if err := r.groups.Delete(r.ctx, entity.NewID[replicagroup.ReplicaGroupKind](r.d.group)); err != nil {
		t.Fatal(err)
	}
	r.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{applying_at}', to_jsonb(now() - interval '1 hour'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, r.d.group.String())
	if err := r.observed.Once(r.ctx); err != nil {
		t.Fatal(err)
	}
	if n := ready(); n != 0 {
		t.Errorf("ready replicas after the report = %d, want none", n)
	}
	if n, a := r.count(recorded, r.d.group), r.count(allocated, r.d.group); n != 1 || a != allocations {
		t.Errorf("recorded = %d, allocations = %d, want them unchanged", n, a)
	}
}

func TestARefusedIncreaseWhileReplacingTakesTheSessionsOff(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.pass(false)
	if got := r.number(r.d.group); got != 1 {
		t.Fatalf("number = %d, want 1", got)
	}
	// The sessions of the harness hold no cpu, so the group alone has to pass the limit.
	r.exec(`UPDATE deployments SET replica_count = 7 WHERE id = $1`, r.d.id)
	r.settle(false, func() bool { return r.failures(r.d.group, deployment.CodeGroupLimit) > 0 })
	r.recheck(r.d.group)
	r.rounds(1)
	if got := r.number(r.d.group); got != 1 {
		t.Errorf("number after the refusal = %d, want the 1 the sessions leave free", got)
	}
	// The sessions are replaced on the approved number.
	r.replace(3, 3)
	if r.approved(r.d.group) != 3 {
		t.Errorf("approved = %d, want 3", r.approved(r.d.group))
	}
}

// untilReplaced passes until no session is left and want replicas of the environment serve.
func (r *replacing) untilReplaced(want, floor int) {
	r.t.Helper()
	for range 60 {
		r.pass(true)
		if got := r.serving(); got < floor {
			r.t.Fatalf("%d replicas serve, less than %d", got, floor)
		}
		if r.unfinishedSessions() == 0 && r.number(r.d.group) == want && r.serving() == want {
			return
		}
	}
	r.t.Fatalf("not replaced: sessions = %d, number = %d, serving = %d", r.unfinishedSessions(), r.number(r.d.group), r.serving())
}

// A content that cannot be made any more still gets the number the sessions leave free, on the
// applied revision, for the same target and for another one.
func TestTheSessionsAreReplacedWhileTheContentCannotBeMade(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{"same revision": false, "new revision": true}
	for name, activate := range cases {
		t.Run(name, func(t *testing.T) {
			r := newReplacing(t, 3, surgeOne)
			r.limitCPU(r.n + 1)
			r.pass(true)
			// A dependency on a component with no address and no token.
			r.exec(`WITH c AS (INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
					VALUES (uuid_generate_v7(), 'a', 'deployment', $1, '{}', 'created') RETURNING id)
				INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id, access_token_id)
				SELECT c.id, uuid_generate_v7(), uuid_generate_v7() FROM c`, r.d.id)
			if activate {
				r.next(r.d, r.d.current, deployment.StrategyRolling, surgeOne)
			}
			r.untilReplaced(3, 3)
			if r.failures(r.d.group, deployment.CodeGroupWaiting) == 0 {
				t.Error("no reason of the waiting content")
			}
			if !r.targets(r.d.group, r.d.current) || r.approved(r.d.group) < 3 {
				t.Errorf("approved = %d, want the applied revision with 3 approved", r.approved(r.d.group))
			}
		})
	}
}

func TestARevertWhileTheSessionsAreReplaced(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.limitCPU(r.n + 1)
	r.pass(true)
	r.next(r.d, r.d.current, deployment.StrategyRolling, surgeOne)
	r.pass(true)
	r.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, r.d.id, r.d.current)
	r.untilReplaced(3, 3)
	r.settle(false, func() bool { return r.targets(r.d.group, r.d.current) })
}

// A replica the environment made after an apply with no answer is not one of the sessions the
// step of the rolling deployment counts.
func TestTheStepOfSessionsDoesNotCountTheReplicasOfTheEnvironment(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, unavailableOne)
	next := r.next(r.d, r.d.current, deployment.StrategyRolling, unavailableOne)
	r.exec(`UPDATE deployments SET state = 'deploying' WHERE id = $1`, r.d.id)
	r.exec(`UPDATE replica_groups SET state = 'deploying', target_revision_id = $2, desired_current_replica_count = 3, desired_target_replica_count = 0
		WHERE id = $1`, r.d.group, next)
	r.exec(`INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
		VALUES ('replica_group_runtime', $1::text, 'replica_group', $2, 'applying', now(), '{}')`, r.d.group.String(), r.d.group)
	r.exec(`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
		VALUES (uuid_generate_v7(), $1, $2, $3, 'running', now(), 'active', 'made-before-the-answer')`, r.d.id, r.d.group, r.d.current)
	got, err := r.store.StepCandidates(r.ctx, deployment.Scan[replicagroup.ReplicaGroupKind]{
		Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != entity.NewID[replicagroup.ReplicaGroupKind](r.d.group) {
		t.Errorf("step candidates = %v, want the group", got)
	}
}

// A report of a job that no longer holds the lease of the observation, by its holder or its
// term, is not kept.
func TestAReportPastTheLeaseOfTheObservationIsNotKept(t *testing.T) {
	t.Parallel()
	r := newReplacing(t, 3, surgeOne)
	r.pass(true)
	r.exec(`INSERT INTO leases (name, holder, term, expires_at) VALUES ($1, 'holder', 2, now() + interval '1 hour')`, observedreplicagroupjob.Name)
	observeUnder := func(holder string, term int64) {
		t.Helper()
		lease := worker.Lease{Name: observedreplicagroupjob.Name, Holder: holder, Term: term}
		// A job of its own is a new observer, whose first report is written.
		job, err := observedreplicagroupjob.New(observedreplicagroupjob.Deps{
			Store: r.observationStore(), Groups: environment.NewReplicaGroupRouter(r.reg), Runtimes: r.reg, Clock: reconcile.SystemClock{},
		}, observedreplicagroupjob.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := job.Under(lease).Once(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	by := func() string {
		return r.text(`SELECT COALESCE(observed->>'reported_by', '') FROM runtime_objects
			WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, r.d.group.String())
	}
	before := by()
	observeUnder("earlier", 2)
	observeUnder("holder", 1)
	if got := by(); got != before {
		t.Errorf("reported_by = %q after a report past the lease, want %q", got, before)
	}
	observeUnder("holder", 2)
	if got := by(); got == before {
		t.Error("the report of the holder is not kept")
	}
}

// observationStore is a store of another server process.
func (r *replacing) observationStore() *workerdeployment.Store {
	r.t.Helper()
	store, err := workerdeployment.New(r.pool, r.wake, workerdeployment.Collaborators{
		Sessions: workersession.NewReplicaSessions(), Contents: testContents(r.t), Environments: r.reg,
	}, workerdeployment.Options{})
	if err != nil {
		r.t.Fatal(err)
	}
	return store
}
