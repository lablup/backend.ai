package workersession_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// sessionless is a replica group an environment runs, whose replicas ask cpu each.
type sessionless struct {
	e                           *sessiontest.Env
	deployment, group, revision uuid.UUID
}

func addSessionless(e *sessiontest.Env, approved, cpu int) sessionless {
	e.T.Helper()
	g := sessionless{e: e, deployment: uuid.Must(uuid.NewV7()), group: uuid.Must(uuid.NewV7()), revision: uuid.Must(uuid.NewV7())}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO deployments (id, name, owner_id, project_id, domain_id, resource_group_id, state, desired_state, state_changed_at, updated_at, replica_count, strategy, strategy_settings)
			VALUES (@p1, @p2, @p3, @p4, @p5, @p6, 'ready', 'ready', now(), now(), 1, 'rolling', '{}')`,
			pgx.NamedArgs{"p1": g.deployment, "p2": "d-" + g.deployment.String(), "p3": e.User, "p4": e.Project, "p5": e.Domain, "p6": e.GroupA})
		e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period) VALUES (@p1, @p2, 1, 0)`, pgx.NamedArgs{"p1": g.revision, "p2": g.deployment})
		e.Exec(tx, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": g.revision, "p2": e.Slot, "p3": cpu})
		e.Exec(tx, `INSERT INTO replica_groups (id, deployment_id, current_revision_id, state, state_changed_at, approved_replica_count) VALUES (@p1, @p2, @p3, 'ready', now(), @p4)`,
			pgx.NamedArgs{"p1": g.group, "p2": g.deployment, "p3": g.revision, "p4": approved})
	})
	return g
}

// observe adds n observed replicas without a session.
func (g sessionless) observe(n int) {
	g.e.T.Helper()
	g.e.Tx(func(tx pgx.Tx) {
		for range n {
			id := uuid.Must(uuid.NewV7())
			g.e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES (@p1, @p2, @p3, @p4, 'terminating', now(), 'inactive', @p5)`,
				pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": id.String()})
		}
	})
}

// check judges a number of replicas of the group and stores it when allowed.
func (g sessionless) check(approved int32) string {
	g.e.T.Helper()
	return g.checkAs(g.revision, approved, 0)
}

// checkAs is check of a revision whose whole devices have memory bytes each.
func (g sessionless) checkAs(revision uuid.UUID, approved int32, memory int64) string {
	g.e.T.Helper()
	var reason string
	err := pgx.BeginFunc(g.e.T.Context(), g.e.Pool, func(tx pgx.Tx) (err error) {
		reason, err = workersession.NewReplicaSessions().CheckReplicas(g.e.T.Context(), tx, deployment.ReplicaCheck{
			Group:         entity.NewID[deployment.ReplicaGroupKind](g.group),
			Owner:         entity.NewID[entity.UserKind](g.e.User),
			Project:       entity.NewID[entity.ProjectKind](g.e.Project),
			Domain:        entity.NewID[entity.DomainKind](g.e.Domain),
			ResourceGroup: entity.NewID[entity.ResourceGroupKind](g.e.GroupA),
			Target:        entity.NewFieldID[deploymententity.RevisionKind](revision),
			Approved:      approved, DeviceMemory: memory,
		})
		if err != nil || reason != "" {
			return err
		}
		_, err = tx.Exec(g.e.T.Context(), `UPDATE replica_groups SET approved_replica_count = $2 WHERE id = $1`, g.group, approved)
		return err
	})
	if err != nil {
		g.e.T.Fatal(err)
	}
	return reason
}

// addRevision adds a revision of the deployment of g that asks cpu and whole devices.
func (g sessionless) addRevision(number, cpu, devices int) uuid.UUID {
	g.e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	g.e.Tx(func(tx pgx.Tx) {
		g.e.Exec(tx, `INSERT INTO deployment_revisions (id, deployment_id, revision_number, termination_grace_period, cuda_devices) VALUES (@p1, @p2, @p3, 0, @p4)`,
			pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": number, "p4": devices})
		g.e.Exec(tx, `INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES (@p1, @p2, @p3)`, pgx.NamedArgs{"p1": id, "p2": g.e.Slot, "p3": cpu})
	})
	return id
}

// run makes revision the one the group runs.
func (g sessionless) run(revision uuid.UUID) {
	g.e.T.Helper()
	g.e.Tx(func(tx pgx.Tx) {
		g.e.Exec(tx, `UPDATE replica_groups SET current_revision_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": revision})
	})
}

// cpuHeld is the cpu the replicas of the user hold.
func cpuHeld(e *sessiontest.Env) string {
	e.T.Helper()
	return held(e, "cpu")
}

// held is what the replicas of the user hold of a slot.
func held(e *sessiontest.Env, slot string) string {
	e.T.Helper()
	owner := entity.NewID[entity.UserKind](e.User)
	total, err := replicausage.New().Total(e.T.Context(), e.Pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		e.T.Fatal(err)
	}
	for _, s := range total.Slots {
		if s.Name == slot {
			return s.Quantity.RatString()
		}
	}
	return "0"
}

func TestAReplicaNumberIsJudgedOnlyWhenItGrows(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 3)
	g := addSessionless(e, 0, 1)
	if got := g.check(4); got == "" {
		t.Fatal("4 replicas of 1 cpu are approved within 3 cpu")
	}
	if got := g.check(3); got != "" {
		t.Fatalf("3 replicas: %s", got)
	}
	// The limit is reached: the same number and a lower one are not judged.
	if got := g.check(3); got != "" {
		t.Errorf("the same number again: %s", got)
	}
	g.observe(3)
	if got := g.check(1); got != "" {
		t.Errorf("a lower number: %s", got)
	}
	if got := cpuHeld(e); got != "3" {
		t.Errorf("cpu held while the replicas end = %s, want 3", got)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replicas SET state = 'terminated', terminated_at = now() WHERE replica_group_id = @p1`, pgx.NamedArgs{"p1": g.group})
	})
	if got := cpuHeld(e); got != "1" {
		t.Errorf("cpu held after the replicas ended = %s, want 1", got)
	}
}

func TestASessionIsPlacedAgainstWhatTheReplicasLeave(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	limitUserCPU(e, sessiontest.CPUPerSession+1)
	g := addSessionless(e, 0, 1)
	if got := g.check(2); got != "" {
		t.Fatalf("2 replicas: %s", got)
	}
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	schedule(t, newStore(t, e), waiting)
	wantWait(t, e, waiting, session.WaitResourceLimit)
}

func TestAReplicaCountsAsAConcurrentSession(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	addSessionless(e, 1, 1)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	s := newStore(t, e)
	candidates(t, s)
	wantWait(t, e, waiting, session.WaitSessionLimit)
}

func TestTwoDeploymentsGrowingAtOnceAreJudgedOneAfterAnother(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 3)
	groups := []sessionless{addSessionless(e, 0, 1), addSessionless(e, 0, 1)}
	start := make(chan struct{})
	got := make(chan string, len(groups))
	for _, g := range groups {
		go func() {
			<-start
			got <- g.check(2)
		}()
	}
	close(start)
	refused := 0
	for range groups {
		if <-got != "" {
			refused++
		}
	}
	if refused != 1 {
		t.Errorf("refused = %d, want 1", refused)
	}
}

func TestFewerReplicasOfALargerRevisionAreJudged(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 12)
	g := addSessionless(e, 0, 1)
	if got := g.check(10); got != "" {
		t.Fatalf("10 replicas of 1 cpu: %s", got)
	}
	if got := g.checkAs(g.addRevision(2, 8, 0), 2, 0); got == "" {
		t.Error("2 replicas of 8 cpu are approved within 12 cpu")
	}
}

func TestTheReturnToALargerRevisionIsJudged(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	limitUserCPU(e, 18)
	g := addSessionless(e, 0, 8)
	if got := g.check(2); got != "" {
		t.Fatalf("2 replicas of 8 cpu: %s", got)
	}
	small := g.addRevision(2, 1, 0)
	if got := g.checkAs(small, 2, 0); got != "" {
		t.Fatalf("the smaller revision: %s", got)
	}
	g.run(small)
	if got := addSessionless(e, 0, 8).check(2); got != "" {
		t.Fatalf("another deployment: %s", got)
	}
	if got := g.checkAs(g.revision, 2, 0); got == "" {
		t.Error("the return to the larger revision is approved past the limit")
	}
}

func TestWholeDevicesHoldTheirMemory(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	cuda := e.NewSlot("cuda.mem")
	// The policy lists cpu only and limits what it does not list.
	policy := e.Policy(100)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE resource_policies SET default_for_unspecified = 'LIMITED' WHERE id = @p1`, pgx.NamedArgs{"p1": policy})
		e.Exec(tx, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@p1, @p2, 'total', 10)`, pgx.NamedArgs{"p1": policy, "p2": e.Slot})
	})
	e.SetUserPolicy(policy)
	g := addSessionless(e, 0, 1)
	gpu := g.addRevision(2, 1, 2)
	if got := g.checkAs(gpu, 1, 100); !strings.Contains(got, "cuda.mem") {
		t.Fatalf("2 devices with cuda.mem not allowed = %q, want a refusal of cuda.mem", got)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@p1, @p2, 'total', 1000)`, pgx.NamedArgs{"p1": policy, "p2": cuda})
	})
	if got := g.checkAs(gpu, 3, 100); got != "" {
		t.Fatalf("3 replicas: %s", got)
	}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object('approved_revision_id', @p3::text, 'approved_device_memory', 100))`,
			pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": gpu.String()})
	})
	if got := held(e, "cuda.mem"); got != "600" {
		t.Errorf("cuda.mem held = %s, want 3 replicas x 2 devices x 100", got)
	}
}

func TestAnApprovalAndAPlacementAtOnceDoNotBothPass(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	limitUserCPU(e, sessiontest.CPUPerSession)
	g := addSessionless(e, 0, sessiontest.CPUPerSession)
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	s := newStore(t, e)
	start := make(chan struct{})
	got := make(chan string, 1)
	go func() {
		<-start
		got <- g.check(1)
	}()
	close(start)
	schedule(t, s, waiting)
	refused := <-got != ""
	if placed := e.State(waiting) != "pending"; placed != refused {
		t.Errorf("placed = %v, refused = %v, want exactly one of the two to hold the limit", placed, refused)
	}
}

// A replica holds what is recorded for it, and what its revision asks while nothing is.
func TestTheAllocationsOfTheReplicasAreSummed(t *testing.T) {
	// Each case is one replica of a revision that asks 2 devices of 100 bytes and 1 cpu.
	cases := map[string]struct {
		recorded []int
		cpu, mem string
	}{
		"whole devices": {recorded: []int{4, 160}, cpu: "4", mem: "160"},
		"shared device": {recorded: []int{1, 30}, cpu: "1", mem: "30"},
		"no record":     {cpu: "1", mem: "200"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			cuda := e.NewSlot("cuda.mem")
			g := addSessionless(e, 0, 1)
			gpu := g.addRevision(2, 1, 2)
			g.run(gpu)
			g.observe(1)
			e.Tx(func(tx pgx.Tx) {
				e.Exec(tx, `UPDATE replicas SET revision_id = @p2 WHERE replica_group_id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": gpu})
				e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
					VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object('approved_revision_id', @p3::text, 'approved_device_memory', 100))`,
					pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": gpu.String()})
				for i, quantity := range tc.recorded {
					e.Exec(tx, `INSERT INTO resource_allocations (replica_id, resource_slot_type_id, requested, used, used_at)
						SELECT id, @p2, @p3, @p3, now() FROM replicas WHERE replica_group_id = @p1`,
						pgx.NamedArgs{"p1": g.group, "p2": []uuid.UUID{e.Slot, cuda}[i], "p3": quantity})
				}
			})
			if cpu, mem := held(e, "cpu"), held(e, "cuda.mem"); cpu != tc.cpu || mem != tc.mem {
				t.Errorf("cpu = %s, cuda.mem = %s, want %s and %s", cpu, mem, tc.cpu, tc.mem)
			}
		})
	}
}

// The session of a replica takes the place its own replica group holds while the sessions of
// the group are replaced.
func TestAReplicaSessionIsPlacedInThePlaceOfItsGroup(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	g := addSessionless(e, 1, 1)
	replica := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
			VALUES (@p1, @p2, @p3, @p4, 'creating', now(), 'inactive')`,
			pgx.NamedArgs{"p1": replica, "p2": g.deployment, "p3": g.group, "p4": g.revision})
	})
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET replica_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": waiting, "p2": replica})
	})
	schedule(t, newStore(t, e), waiting)
	if got := e.State(waiting); got == "pending" {
		t.Error("the session of the replica waits on the place of its own group")
	}
}

// A replica of the environment of the same revision fills the place: the session of a replica
// has none left to take.
func TestAReplicaSessionHasNoPlaceThatAReplicaOfTheEnvironmentFills(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	e.AddAgent(agentA(), e.GroupA, 16)
	e.LimitUser(e.GroupA, 1)
	g := addSessionless(e, 1, 1)
	replica, running := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES (@p1, @p2, @p3, @p4, 'creating', now(), 'inactive', NULL), (@p5, @p2, @p3, @p4, 'running', now(), 'active', @p6)`,
			pgx.NamedArgs{"p1": replica, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": running, "p6": running.String()})
	})
	waiting, _ := e.AddSession(e.GroupA, "waiting")
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE sessions SET replica_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": waiting, "p2": replica})
	})
	schedule(t, newStore(t, e), waiting)
	if got := e.State(waiting); got != "pending" {
		t.Errorf("state = %s, want pending: the place is filled", got)
	}
}

// A way back counts the devices of the revision it leaves with their own memory: 3 replicas of
// a revision of 2 devices of 24 hold 144, not 2 devices of the 80 of the current one.
func TestAWayBackCountsTheDeviceMemoryOfTheRevisionItLeaves(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	cuda := e.NewSlot("cuda.mem")
	policy := e.Policy(100)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES (@p1, @p2, 'total', 100), (@p1, @p3, 'total', 300)`,
			pgx.NamedArgs{"p1": policy, "p2": e.Slot, "p3": cuda})
	})
	e.SetUserPolicy(policy)
	g := addSessionless(e, 0, 1)
	first, second := g.addRevision(2, 1, 1), g.addRevision(3, 1, 2)
	g.run(first)
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replica_groups SET approved_replica_count = 4, target_revision_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": second})
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object(
				'approved_revision_id', @p3::text, 'approved_device_memory', 24, 'approved_surge', 1,
				'previous', jsonb_build_object('revision_id', @p4::text, 'replicas', 3, 'device_memory', 80)))`,
			pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": second.String(), "p4": first.String()})
		for range 3 {
			id := uuid.Must(uuid.NewV7())
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
				pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": second, "p5": id.String()})
		}
	})
	back := func(previous *deployment.PreviousApproval) string {
		var reason string
		err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) (err error) {
			reason, err = workersession.NewReplicaSessions().CheckReplicas(t.Context(), tx, deployment.ReplicaCheck{
				Group: entity.NewID[deployment.ReplicaGroupKind](g.group), Owner: entity.NewID[entity.UserKind](e.User),
				Project: entity.NewID[entity.ProjectKind](e.Project), Domain: entity.NewID[entity.DomainKind](e.Domain),
				ResourceGroup: entity.NewID[entity.ResourceGroupKind](e.GroupA),
				Target:        entity.NewFieldID[deploymententity.RevisionKind](first), Approved: 3, DeviceMemory: 80,
				Previous: previous,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return reason
	}
	if got := back(nil); !strings.Contains(got, "cuda.mem") {
		t.Errorf("without the memory of the revision left = %q, want a refusal of cuda.mem", got)
	}
	left := &deployment.PreviousApproval{Revision: entity.NewFieldID[deploymententity.RevisionKind](second), DeviceMemory: 24}
	if got := back(left); got != "" {
		t.Errorf("the way back: %s", got)
	}
}

// A group under a replacement whose sessions are replaced holds its number less what the
// sessions hold; once they ended, its whole number.
func TestAGroupUnderAReplacementHoldsWhatItsSessionsDoNot(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	g := addSessionless(e, 4, 1)
	next := g.addRevision(2, 2, 0)
	// 2 sessions of the current revision and 3 replicas of the environment of the next one.
	sessions := []uuid.UUID{}
	replicas := []uuid.UUID{}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replica_groups SET target_revision_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": next})
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object(
				'approved_revision_id', @p3::text, 'approved_surge', 1,
				'previous', jsonb_build_object('revision_id', @p4::text, 'replicas', 3)))`,
			pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": next.String(), "p4": g.revision.String()})
		for range 2 {
			id := uuid.Must(uuid.NewV7())
			replicas = append(replicas, id)
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
				VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active')`, pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision})
			runtime := uuid.Must(uuid.NewV7())
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
				VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
				pgx.NamedArgs{"p1": runtime, "p2": g.deployment, "p3": g.group, "p4": next, "p5": runtime.String()})
		}
		third := uuid.Must(uuid.NewV7())
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
			pgx.NamedArgs{"p1": third, "p2": g.deployment, "p3": g.group, "p4": next, "p5": third.String()})
	})
	for i := range replicas {
		id, _ := e.AddSession(e.GroupA, "s"+strconv.Itoa(i))
		sessions = append(sessions, id)
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE sessions SET replica_id = @p2, state = 'running' WHERE id = @p1`, pgx.NamedArgs{"p1": id, "p2": replicas[i]})
		})
	}
	check := func(wantReplicas int64, wantCPU string) {
		t.Helper()
		owner := entity.NewID[entity.UserKind](e.User)
		total, err := replicausage.New().Total(t.Context(), e.Pool, replicausage.Filter{Owner: &owner})
		if err != nil {
			t.Fatal(err)
		}
		if got := cpuHeld(e); total.Replicas != wantReplicas || got != wantCPU {
			t.Errorf("held = %d replicas, %s cpu, want %d and %s", total.Replicas, got, wantReplicas, wantCPU)
		}
	}
	check(2, "4")
	// The replicas of sessions are ending and their sessions ended.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replicas SET state = 'terminating', traffic = 'inactive' WHERE id = ANY(@p1)`, pgx.NamedArgs{"p1": replicas})
		e.Exec(tx, `UPDATE sessions SET state = 'terminated', terminated_at = now() WHERE id = ANY(@p1)`, pgx.NamedArgs{"p1": sessions})
	})
	check(4, "8")
}

// A replica of the environment of the revision being replaced takes the place the sessions leave
// and holds what that one asks: 1 replica of 8 cpu, not 1 cpu of the approved revision.
func TestAReplicaOfTheRevisionReplacedHoldsWhatItAsksBesideTheSessions(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	g := addSessionless(e, 4, 8)
	next := g.addRevision(2, 1, 0)
	replicas := []uuid.UUID{}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replica_groups SET target_revision_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": next})
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object(
				'approved_revision_id', @p3::text, 'approved_surge', 1,
				'previous', jsonb_build_object('revision_id', @p4::text, 'replicas', 3)))`,
			pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": next.String(), "p4": g.revision.String()})
		for range 3 {
			id := uuid.Must(uuid.NewV7())
			replicas = append(replicas, id)
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
				VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active')`, pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision})
		}
		runtime := uuid.Must(uuid.NewV7())
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
			pgx.NamedArgs{"p1": runtime, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": runtime.String()})
	})
	for i := range replicas {
		id, _ := e.AddSession(e.GroupA, "s"+strconv.Itoa(i))
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE sessions SET replica_id = @p2, state = 'running' WHERE id = @p1`, pgx.NamedArgs{"p1": id, "p2": replicas[i]})
		})
	}
	owner := entity.NewID[entity.UserKind](e.User)
	total, err := replicausage.New().Total(t.Context(), e.Pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	if got := cpuHeld(e); total.Replicas != 1 || got != "8" {
		t.Errorf("held = %d replicas, %s cpu, want 1 and 8", total.Replicas, got)
	}
}

// 3 sessions and 1 replica of the environment that never gets ready stay within a limit of 4
// with the fixed revision approved with a surge of 1.
func TestAnEarlierReplicaThatStaysDoesNotRefuseTheFixedRevision(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	g := addSessionless(e, 4, 1)
	next := g.addRevision(2, 1, 0)
	replicas := []uuid.UUID{}
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE replica_groups SET target_revision_id = @p2 WHERE id = @p1`, pgx.NamedArgs{"p1": g.group, "p2": next})
		e.Exec(tx, `INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
			VALUES ('replica_group_runtime', @p1::text, 'replica_group', @p2, 'applied', now(), jsonb_build_object(
				'approved_revision_id', @p3::text, 'approved_surge', 1,
				'previous', jsonb_build_object('revision_id', @p4::text, 'replicas', 3)))`,
			pgx.NamedArgs{"p1": g.group.String(), "p2": g.group, "p3": next.String(), "p4": g.revision.String()})
		for range 3 {
			id := uuid.Must(uuid.NewV7())
			replicas = append(replicas, id)
			e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
				VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active')`, pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision})
		}
		runtime := uuid.Must(uuid.NewV7())
		e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
			VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
			pgx.NamedArgs{"p1": runtime, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": runtime.String()})
	})
	for i := range replicas {
		id, _ := e.AddSession(e.GroupA, "s"+strconv.Itoa(i))
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE sessions SET replica_id = @p2, state = 'running' WHERE id = @p1`, pgx.NamedArgs{"p1": id, "p2": replicas[i]})
		})
	}
	owner := entity.NewID[entity.UserKind](e.User)
	total, err := replicausage.New().Total(t.Context(), e.Pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	if got := cpuHeld(e); total.Replicas != 1 || got != "1" {
		t.Errorf("held = %d replicas, %s cpu, want 1 and 1", total.Replicas, got)
	}
}

// The session of a replica takes one place of its group: the other sessions and the replicas of
// the environment still count against the limits.
func TestAReplicaSessionTakesOnePlaceOfItsGroup(t *testing.T) {
	cases := map[string]struct {
		limit int
		waits bool
	}{
		"the approved number fits the limit": {limit: 3},
		"the approved number passes it":      {limit: 2, waits: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := sessiontest.New(t, dbtest.New(t))
			e.AddAgent(agentA(), e.GroupA, 16)
			e.LimitUser(e.GroupA, tc.limit)
			g := addSessionless(e, 3, 1)
			g.e.Tx(func(tx pgx.Tx) {
				id := uuid.Must(uuid.NewV7())
				e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, runtime_id)
					VALUES (@p1, @p2, @p3, @p4, 'running', now(), 'active', @p5)`,
					pgx.NamedArgs{"p1": id, "p2": g.deployment, "p3": g.group, "p4": g.revision, "p5": id.String()})
			})
			var waiting uuid.UUID
			for _, state := range []string{"running", "pending"} {
				session, _ := e.AddSession(e.GroupA, state)
				replica := uuid.Must(uuid.NewV7())
				e.Tx(func(tx pgx.Tx) {
					e.Exec(tx, `INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
						VALUES (@p1, @p2, @p3, @p4, 'creating', now(), 'inactive')`,
						pgx.NamedArgs{"p1": replica, "p2": g.deployment, "p3": g.group, "p4": g.revision})
					e.Exec(tx, `UPDATE sessions SET replica_id = @p2, state = @p3 WHERE id = @p1`, pgx.NamedArgs{"p1": session, "p2": replica, "p3": state})
				})
				waiting = session
			}
			schedule(t, newStore(t, e), waiting)
			if tc.waits {
				wantWait(t, e, waiting, session.WaitSessionLimit)
				return
			}
			if got := e.State(waiting); got == "pending" {
				t.Error("the session waits within the approved number")
			}
		})
	}
}
