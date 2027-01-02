package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
)

// limitContents judges the numbers as the sessions do and makes an empty container.
type limitContents struct{ *workersession.ReplicaSessions }

func (limitContents) Container(context.Context, pgx.Tx, entity.DeploymentID, deployment.ReplicaSession) (deployment.ContainerResult, error) {
	return deployment.ContainerResult{}, nil
}

type placingFake struct{ id entity.ExecutionEnvironmentID }

func (p placingFake) ReplicaEnvironments() (executionenvironment.ReplicaEnvironments, bool) {
	ids := []entity.ExecutionEnvironmentID{p.id}
	return executionenvironment.ReplicaEnvironments{Placing: ids, Built: ids}, true
}

func TestAReplicaGroupPastTheLimitsKeepsItsApprovedNumberAndRecordsWhy(t *testing.T) {
	t.Parallel()
	env := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	h := newHarnessCollab(t, workerdeployment.Collaborators{
		Sessions: fakeSessions{}, Contents: limitContents{workersession.NewReplicaSessions()}, Environments: placingFake{id: env},
	})
	h.exec(`INSERT INTO execution_environments (id, name, kind) VALUES ($1, $2, 'fake')`, env, "env"+tail())
	h.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, h.rg, env)
	slot := h.scan(`SELECT id FROM resource_slot_types WHERE slot_name = 'cpu'`)
	policy := h.scan(`INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id`)
	h.exec(`INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES ($1, $2, 'total', 3)`, policy, slot)
	h.exec(`UPDATE projects SET resource_policy_id = $2 WHERE id = $1`, h.proj, policy)

	group := func(replicas int) uuid.UUID {
		d := h.newDeployed("rolling", `{}`, 0)
		h.exec(`UPDATE deployment_revisions SET content_complete = true WHERE id = $1`, d.current)
		h.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity) VALUES ($1, $2, 1)`, d.current, slot)
		h.exec(`UPDATE deployments SET replica_count = $2 WHERE id = $1`, d.id, replicas)
		h.exec(`UPDATE replica_groups SET current_revision_id = $2, desired_current_replica_count = $3 WHERE id = $1`, d.group, d.current, replicas)
		return d.group
	}
	approved := func(id uuid.UUID) int {
		return h.count(`SELECT approved_replica_count FROM replica_groups WHERE id = $1`, id)
	}
	plan := func(id uuid.UUID) (deployment.GroupApplies, error) {
		return h.store.PlanApplies(h.ctx, deployment.GroupReady, []deployment.ReplicaGroupID{entity.NewID[deployment.ReplicaGroupKind](id)}, nil)
	}

	big := group(4)
	got, err := plan(big)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Applies) != 0 || len(got.Refused) != 1 || approved(big) != 0 {
		t.Fatalf("applies = %+v, approved = %d, want a refusal", got, approved(big))
	}
	if n := h.count(`SELECT count(*) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code = $2`, big, deployment.CodeGroupLimit); n != 1 {
		t.Errorf("failure rows = %d, want 1", n)
	}

	// Two deployments grow at once: one is approved.
	groups := []uuid.UUID{group(2), group(2)}
	start := make(chan struct{})
	results := make(chan error, len(groups))
	for _, id := range groups {
		go func() {
			<-start
			_, err := plan(id)
			results <- err
		}()
	}
	close(start)
	for range groups {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if total := approved(groups[0]) + approved(groups[1]); total != 2 {
		t.Errorf("approved = %d, want 2", total)
	}
}

// limitCPU limits the cpu of the project of the harness and returns the policy.
func (e *envHarness) limitCPU(cpu int) uuid.UUID {
	e.t.Helper()
	policy := e.scan(`INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id`)
	e.exec(`INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity)
		SELECT $1, id, 'total', $2 FROM resource_slot_types WHERE slot_name = 'cpu'`, policy, cpu)
	e.exec(`UPDATE projects SET resource_policy_id = $2 WHERE id = $1`, e.proj, policy)
	return policy
}

func (e *envHarness) approved(group uuid.UUID) int {
	return e.count(`SELECT approved_replica_count FROM replica_groups WHERE id = $1`, group)
}

// recheck makes the last apply of the group old enough to be applied again.
func (e *envHarness) recheck(group uuid.UUID) {
	e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{applied,at}', to_jsonb(now() - interval '1 hour'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, group.String())
}

func TestARefusedIncreaseKeepsApplyingTheApprovedNumber(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	policy := e.limitCPU(3)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.rounds(3)
	const observations = `SELECT count(*) FROM runtime_observations WHERE target_id = $1`
	rows := e.count(observations, d.group)

	e.exec(`UPDATE deployments SET replica_count = 5, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })
	// A long backoff, so that the refusal is not judged again during the test.
	e.exec(`UPDATE transition_history SET attempts = 20, updated_at = now() WHERE target_id = $1 AND result = 'failure'`, d.group)

	calls := len(e.groups.applied)
	e.rounds(3)
	if len(e.groups.applied) != calls {
		t.Errorf("applied %d times within the recheck", len(e.groups.applied)-calls)
	}
	e.recheck(d.group)
	e.rounds(1)
	if len(e.groups.applied) != calls+1 {
		t.Errorf("applied %d times after the recheck, want once", len(e.groups.applied)-calls)
	}
	if e.number(d.group) != 3 || e.approved(d.group) != 3 {
		t.Errorf("number = %d, approved = %d, want 3", e.number(d.group), e.approved(d.group))
	}
	latest := e.text(`SELECT result || ' ' || COALESCE(error_code, '') || ' ' || attempts FROM transition_history
		WHERE target_id = $1 AND phase = 'apply' ORDER BY created_at DESC, id DESC LIMIT 1`, d.group)
	if want := "failure " + deployment.CodeGroupLimit + " 20"; latest != want {
		t.Errorf("latest row = %q, want %q", latest, want)
	}
	if n := e.count(observations, d.group); n != rows {
		t.Errorf("%d observations after the held applies, want %d", n, rows)
	}

	e.exec(`UPDATE resource_policy_slots SET quantity = 5 WHERE resource_policy_id = $1`, policy)
	e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND result = 'failure'`, d.group)
	e.settle(false, func() bool { return e.number(d.group) == 5 })
	if got := e.approved(d.group); got != 5 {
		t.Errorf("approved = %d, want 5", got)
	}
}

func TestTheApprovedNumberIsDroppedWhenADeploymentEnds(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"terminated": `UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`,
		"forced":     `UPDATE deployments SET desired_state = 'terminated', force_requested_at = now() WHERE id = $1`,
	}
	for name, end := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			d := e.fresh()
			e.settle(false, func() bool { return e.number(d.group) == 3 })
			if got := e.approved(d.group); got != 3 {
				t.Fatalf("approved = %d, want 3", got)
			}
			e.exec(end, d.id)
			e.settle(false, func() bool { return e.approved(d.group) == 0 })
		})
	}
}

func TestAnApprovedNumberIsHeldWhileItsCallFails(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.groups.err = errors.New("unreachable")
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupUnreached) > 0 })
	owner := entity.NewID[entity.UserKind](e.owner)
	total, err := replicausage.New().Total(e.ctx, e.pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	cpu := ""
	for _, s := range total.Slots {
		if s.Name == "cpu" {
			cpu = s.Quantity.RatString()
		}
	}
	if e.approved(d.group) != 3 || total.Replicas != 3 || cpu != "3" {
		t.Errorf("approved = %d, replicas = %v, cpu = %s, want 3", e.approved(d.group), total.Replicas, cpu)
	}
}

func TestAReplacementIsApprovedWithItsSurge(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.replace(d.id, d.group, d.current, 1)
	e.settle(false, func() bool { return e.approved(d.group) > 3 })
	last := e.groups.applied[len(e.groups.applied)-1]
	if want := 3 + int(last.MaxSurge); e.approved(d.group) != want || e.number(d.group) != 3 {
		t.Errorf("approved = %d, number = %d, want %d approved and 3 run", e.approved(d.group), e.number(d.group), want)
	}
}

// The environment of a group is gone: its mark goes and nothing holds the approved number.
func TestTheApprovedNumberIsDroppedWithADeletedEnvironment(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.exec(`UPDATE resource_groups SET execution_environment_id = NULL WHERE id = $1`, e.rg)
	e.exec(`DELETE FROM execution_environments WHERE id = $1`, e.env)
	if _, err := e.store.DueGroupDeletions(e.ctx, time.Hour, 1); err != nil {
		t.Fatal(err)
	}
	if e.approved(d.group) != 0 || e.marks(d.group) != 0 {
		t.Errorf("approved = %d, marks = %d, want none", e.approved(d.group), e.marks(d.group))
	}
}

// expire ends the backoff of the failures of the group.
func (e *envHarness) expire(group uuid.UUID) {
	e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND result = 'failure'`, group)
}

// replace starts the replacement of the revision current of a group by one that asks cpu for
// each replica.
func (e *envHarness) replace(dep, group, current uuid.UUID, cpu float64) uuid.UUID {
	e.t.Helper()
	next := e.revision(dep, 2)
	e.exec(`UPDATE deployment_revisions r SET (image_id, cluster_mode, cluster_size, content_complete, container_uid,
			container_main_gid, supplementary_gids, use_sudo, interpolation_delimiters, image_command, image_service_ports) =
		(SELECT image_id, cluster_mode, cluster_size, content_complete, container_uid, container_main_gid, supplementary_gids,
			use_sudo, interpolation_delimiters, image_command, image_service_ports FROM deployment_revisions WHERE id = $2)
		WHERE r.id = $1`, next, current)
	e.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, s.resource_slot_type_id, CASE WHEN t.slot_name = 'cpu' THEN $3::numeric ELSE s.quantity END
		FROM deployment_revision_resource_slots s
		JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
		WHERE s.deployment_revision_id = $2`, next, current, cpu)
	e.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, dep, next)
	e.exec(`UPDATE replica_groups SET current_revision_id = $2, target_revision_id = $3 WHERE id = $1`, group, current, next)
	return next
}

// The replicas of the replaced revision are not observed yet, and still count beside the surge of
// a smaller one.
func TestAReplacementByASmallerRevisionHoldsTheReplacedOneAndTheSurge(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.groups.err = errors.New("unreachable")
	e.replace(d.id, d.group, d.current, 0.5)
	e.settle(false, func() bool { return e.approved(d.group) > 3 })

	owner := entity.NewID[entity.UserKind](e.owner)
	total, err := replicausage.New().Total(e.ctx, e.pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	// 3 replicas of 1 cpu and a surge of 2 replicas of 0.5 cpu.
	cpu := ""
	for _, s := range total.Slots {
		if s.Name == "cpu" {
			cpu = s.Quantity.RatString()
		}
	}
	if cpu != "4" || total.Replicas != 5 {
		t.Errorf("cpu = %s, replicas = %d, want 4 and 5", cpu, total.Replicas)
	}
}

func TestAFailedHeldCallKeepsTheCountOfTheRefusals(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.limitCPU(3)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.exec(`UPDATE deployments SET replica_count = 5, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })
	expire := func() {
		e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND result = 'failure'`, d.group)
	}
	const attempts = `SELECT max(attempts) FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code = $2`

	// Nothing new to send: the refusal is counted without a call.
	calls, before := len(e.groups.applied), e.count(attempts, d.group, deployment.CodeGroupLimit)
	expire()
	e.rounds(1)
	if len(e.groups.applied) != calls || e.count(attempts, d.group, deployment.CodeGroupLimit) != before+1 {
		t.Errorf("calls = %d, attempts = %d, want no call and %d", len(e.groups.applied)-calls, e.count(attempts, d.group, deployment.CodeGroupLimit), before+1)
	}

	e.groups.err = errors.New("unreachable")
	e.recheck(d.group)
	expire()
	e.rounds(1)
	expire()
	e.rounds(1)
	if got := e.count(attempts, d.group, deployment.CodeGroupLimit); got != before+3 {
		t.Errorf("attempts = %d, want %d", got, before+3)
	}
	if n := e.failures(d.group, deployment.CodeGroupUnreached); n != 0 {
		t.Errorf("%d rows of the failed call, want none", n)
	}
	message := e.text(`SELECT message FROM transition_history WHERE target_id = $1 AND result = 'failure' AND error_code = $2
		ORDER BY created_at DESC, id DESC LIMIT 1`, d.group, deployment.CodeGroupLimit)
	if !strings.Contains(message, deployment.CodeGroupUnreached) {
		t.Errorf("message = %q, want the failed call in it", message)
	}
}

func TestARequestOtherThanTheRefusedOneIsJudgedAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.limitCPU(4)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.exec(`UPDATE deployments SET replica_count = 6, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })
	e.exec(`UPDATE transition_history SET attempts = 20, updated_at = now() WHERE target_id = $1 AND result = 'failure'`, d.group)

	e.exec(`UPDATE deployments SET replica_count = 4, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 4 })
	if got := e.approved(d.group); got != 4 {
		t.Errorf("approved = %d, want 4", got)
	}
}

func TestADecreaseUnderARefusedRevisionLowersTheApprovedNumber(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.limitCPU(3)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.replace(d.id, d.group, d.current, 2)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })

	e.exec(`UPDATE deployments SET replica_count = 1, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 1 && e.approved(d.group) == 1 })
}

// A bigger number was approved and its call got no answer: a refusal of a bigger one applies it.
func TestARefusalAppliesTheApprovedNumberWithNoAnswer(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.limitCPU(8)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.groups.err = errors.New("unreachable")
	e.exec(`UPDATE deployments SET replica_count = 8, updated_at = now() WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.approved(d.group) == 8 })

	e.exec(`UPDATE deployments SET replica_count = 9, updated_at = now() WHERE id = $1`, d.id)
	e.groups.err = nil
	e.expire(d.group)
	e.settle(false, func() bool { return e.number(d.group) == 8 })
	if n := e.failures(d.group, deployment.CodeGroupLimit); n == 0 {
		t.Error("no refusal is recorded")
	}
}

func TestARefusedRevertRunsTheCurrentRevisionWithTheKeptNumber(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	policy := e.limitCPU(20)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	next := e.replace(d.id, d.group, d.current, 0.5)
	e.settle(false, func() bool { return e.groups.applied[len(e.groups.applied)-1].Target.UUID() == next })

	e.exec(`UPDATE resource_policy_slots SET quantity = 4 WHERE resource_policy_id = $1`, policy)
	e.exec(`UPDATE replica_groups SET target_revision_id = $2 WHERE id = $1`, d.group, d.current)
	e.exec(`UPDATE deployments SET target_revision_id = $2, replica_count = 10, updated_at = now() WHERE id = $1`, d.id, d.current)
	e.settle(false, func() bool { return e.groups.applied[len(e.groups.applied)-1].Target.UUID() == d.current })
	if e.number(d.group) != 3 || e.approved(d.group) != 3 {
		t.Errorf("number = %d, approved = %d, want 3", e.number(d.group), e.approved(d.group))
	}
	// The way back the limits refuse with its surge runs none.
	if last := e.groups.applied[len(e.groups.applied)-1]; last.MaxSurge != 0 || last.MaxUnavailable < 1 {
		t.Errorf("steps of the way back = %d, %d, want no surge", last.MaxSurge, last.MaxUnavailable)
	}
}

func TestADecreaseDuringAReplacementLowersWhatIsHeld(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.groups.err = errors.New("unreachable")
	e.replace(d.id, d.group, d.current, 0.5)
	e.settle(false, func() bool { return e.approved(d.group) > 3 })
	e.exec(`UPDATE deployments SET replica_count = 1, updated_at = now() WHERE id = $1`, d.id)
	e.expire(d.group)
	e.settle(false, func() bool { return e.approved(d.group) == 2 })

	owner := entity.NewID[entity.UserKind](e.owner)
	total, err := replicausage.New().Total(e.ctx, e.pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	// 1 replica of 1 cpu and a surge of 1 replica of 0.5 cpu.
	cpu := ""
	for _, s := range total.Slots {
		if s.Name == "cpu" {
			cpu = s.Quantity.RatString()
		}
	}
	if cpu != "3/2" || total.Replicas != 2 {
		t.Errorf("cpu = %s, replicas = %d, want 3/2 and 2", cpu, total.Replicas)
	}
}

// A group refused before its first call has no mark, so a change of the environment applies to it.
func TestARefusedGroupIsNotPinnedToItsEnvironment(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	policy := e.limitCPU(0)
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupLimit) > 0 })
	if e.marks(d.group) != 0 {
		t.Fatalf("marks = %d, want none", e.marks(d.group))
	}
	e.exec(`UPDATE resource_groups SET execution_environment_id = NULL WHERE id = $1`, e.rg)
	e.exec(`UPDATE resource_policy_slots SET quantity = 3 WHERE resource_policy_id = $1`, policy)
	e.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1 AND result = 'failure'`, d.group)
	e.rounds(3)
	if e.marks(d.group) != 0 || len(e.groups.applied) != 0 {
		t.Errorf("marks = %d, calls = %d, want the group left to its sessions", e.marks(d.group), len(e.groups.applied))
	}
}

// A revert approved under a refusal whose call failed is sent again during the backoff.
func TestAnApprovedRevertIsSentAgainAfterItsCallFails(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	policy := e.limitCPU(20)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	next := e.replace(d.id, d.group, d.current, 0.5)
	e.settle(false, func() bool { return e.groups.applied[len(e.groups.applied)-1].Target.UUID() == next })

	e.exec(`UPDATE resource_policy_slots SET quantity = 4 WHERE resource_policy_id = $1`, policy)
	e.groups.err = errors.New("unreachable")
	e.exec(`UPDATE replica_groups SET target_revision_id = $2 WHERE id = $1`, d.group, d.current)
	e.exec(`UPDATE deployments SET target_revision_id = $2, replica_count = 10, updated_at = now() WHERE id = $1`, d.id, d.current)
	const failed = `SELECT count(*) FROM runtime_objects WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text
		AND observed ? 'held_failure'`
	e.settle(false, func() bool { return e.count(failed, d.group.String()) == 1 })

	// The refusal backs off for long, and the recheck of the failed call has passed.
	e.groups.err = nil
	e.exec(`UPDATE transition_history SET attempts = 20, updated_at = now() WHERE target_id = $1 AND result = 'failure'`, d.group)
	e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{held_failure,at}', to_jsonb(now() - interval '1 hour'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, d.group.String())
	e.settle(false, func() bool {
		return e.text(`SELECT observed->'applied'->>'target' FROM runtime_objects
			WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, d.group.String()) == d.current.String()
	})
	if e.approved(d.group) != 3 {
		t.Errorf("approved = %d, want 3", e.approved(d.group))
	}
}

// A way back after a call with no answer is applied with no surge when the limits refuse the
// one: 1 replica of 4 cpu within 6, not 2.
func TestAWayBackAfterAnUnansweredCallRunsWithoutTheRefusedSurge(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d := e.fresh()
	policy := e.limitCPU(20)
	e.exec(`UPDATE deployments SET replica_count = 1, strategy_settings = '{"max_surge": {"count": 1}, "max_unavailable": {"count": 0}}' WHERE id = $1`, d.id)
	e.exec(`UPDATE deployment_revision_resource_slots s SET quantity = 4 FROM resource_slot_types t
		WHERE t.id = s.resource_slot_type_id AND t.slot_name = 'cpu' AND s.deployment_revision_id = $1`, d.current)
	e.settle(false, func() bool { return e.number(d.group) == 1 })
	e.exec(`UPDATE resource_policy_slots SET quantity = 6 WHERE resource_policy_id = $1`, policy)
	e.groups.err = errors.New("unreachable")
	next := e.replace(d.id, d.group, d.current, 2)
	const sent = `SELECT count(*) FROM runtime_objects WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text
		AND observed->>'sending' = $2::text`
	e.settle(false, func() bool { return e.count(sent, d.group.String(), next.String()) == 1 })

	e.groups.err = nil
	e.exec(`UPDATE replica_groups SET target_revision_id = $2 WHERE id = $1`, d.group, d.current)
	e.exec(`UPDATE deployments SET target_revision_id = $2, updated_at = now() WHERE id = $1`, d.id, d.current)
	e.expire(d.group)
	e.settle(false, func() bool {
		last := e.groups.applied[len(e.groups.applied)-1]
		return last.Target.UUID() == d.current && last.MaxSurge == 0
	})
	if e.number(d.group) != 1 || e.approved(d.group) != 1 {
		t.Errorf("number = %d, approved = %d, want 1", e.number(d.group), e.approved(d.group))
	}
}
