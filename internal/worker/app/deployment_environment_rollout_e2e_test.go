package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
)

func (g *envGroups) Scale(ctx context.Context, group replicagroup.ReplicaGroupID, scale replicagroup.Scale) (replicagroup.Reply, error) {
	g.scales++
	return g.MemoryReplicaGroups.Scale(ctx, group, scale)
}

// reported are the replicas of one revision in one state as an environment reports them.
type reported struct {
	revision uuid.UUID
	state    replicagroup.ReplicaState
	n        int
	reason   string
	// from is the number of the first replica: a replica that ended does not come back.
	from int
}

// observe records one report of the marked group, as a pass of the observation job does.
func (e *envHarness) observe(group uuid.UUID, sets ...reported) {
	e.t.Helper()
	groups, err := e.store.ObservableGroups(e.ctx, deployment.ReplicaGroupID{}, 10)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, g := range groups {
		if g.ID.UUID() != group {
			continue
		}
		report := replicagroup.ReplicaGroupReport{Group: g.ID}
		for _, set := range sets {
			for i := range set.n {
				report.Replicas = append(report.Replicas, replicagroup.ReplicaReport{
					ID: fmt.Sprintf("%s-%d", set.revision, set.from+i), Revision: entity.NewFieldID[deploymententity.RevisionKind](set.revision),
					State: set.state, Reason: set.reason,
				})
			}
		}
		result, err := e.store.RecordObservation(e.ctx, g, report)
		if err != nil {
			e.t.Fatal(err)
		}
		// The job ends a replica only once it stayed missing.
		g.Gone = map[string]time.Time{}
		for _, id := range result.Missing {
			g.Gone[id] = g.At
		}
		if _, err := e.store.RecordObservation(e.ctx, g, report); err != nil {
			e.t.Fatal(err)
		}
		return
	}
	e.t.Fatalf("the replica group %s is not observed", group)
}

func ready(revision uuid.UUID, n int) reported {
	return reported{revision: revision, state: replicagroup.ReplicaReady, n: n}
}

// appliedTo is the last content applied to the group, false when none was.
func (e *envHarness) appliedTo(group uuid.UUID) (replicagroup.ReplicaGroupSpec, bool) {
	for i := len(e.groups.applied) - 1; i >= 0; i-- {
		if e.groups.applied[i].Group.UUID() == group {
			return e.groups.applied[i], true
		}
	}
	return replicagroup.ReplicaGroupSpec{}, false
}

func (e *envHarness) targets(group, revision uuid.UUID) bool {
	spec, ok := e.appliedTo(group)
	return ok && spec.Target.UUID() == revision
}

func (e *envHarness) groupState(group uuid.UUID) string {
	return e.text(`SELECT state FROM replica_groups WHERE id = $1`, group)
}

// served is a ready deployment of three replicas of its first revision on the environment.
func (e *envHarness) served() deployed {
	e.t.Helper()
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.observe(d.group, ready(d.current, 3))
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	return d
}

// next makes a second revision, as complete as from, the one the deployment aims at.
func (e *envHarness) next(d deployed, from uuid.UUID, strategy, settings string) uuid.UUID {
	e.t.Helper()
	revision := e.activate(d.id, 2, strategy, settings)
	e.copyContent(from, revision)
	return revision
}

// copyContent gives the revision to the content and the resource slots of the revision from.
func (e *envHarness) copyContent(from, to uuid.UUID) {
	e.t.Helper()
	e.exec(`UPDATE deployment_revisions r SET (image_id, cluster_mode, cluster_size, content_complete, container_uid,
			container_main_gid, supplementary_gids, use_sudo, interpolation_delimiters, image_command, image_service_ports) =
		(SELECT image_id, cluster_mode, cluster_size, content_complete, container_uid, container_main_gid, supplementary_gids,
			use_sudo, interpolation_delimiters, image_command, image_service_ports FROM deployment_revisions WHERE id = $2)
		WHERE r.id = $1`, to, from)
	e.exec(`INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
		SELECT $1, resource_slot_type_id, quantity FROM deployment_revision_resource_slots WHERE deployment_revision_id = $2`, to, from)
}

// timeOut moves the start of the deployment past its timeout.
func (e *envHarness) timeOut(dep uuid.UUID) {
	e.exec(`UPDATE deployments SET deploying_timeout_seconds = 1800, state_changed_at = now() - interval '1 hour' WHERE id = $1`, dep)
}

func TestARollingDeploymentOfAnEnvironmentGroupEndsWhenEveryReplicaIsReplaced(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.served()
	next := e.next(d, d.current, deployment.StrategyRolling, `{"max_surge":{"percent":0.5},"max_unavailable":{"percent":0.5}}`)

	// Replicas of the target before the environment took it end nothing.
	e.retry = true
	e.groups.reply = replicagroup.Reply{Rejected: true, Code: "refused", Message: "no room"}
	e.settle(false, func() bool { return e.failures(d.group, "refused") > 0 })
	e.observe(d.group, reported{revision: next, state: replicagroup.ReplicaReady, n: 3, from: 100})
	e.rounds(3)
	if e.groupState(d.group) != "deploying" {
		t.Fatalf("group = %s before the environment took the target", e.groupState(d.group))
	}
	e.observe(d.group, reported{revision: d.current, state: replicagroup.ReplicaReady, n: 3, from: 200})

	e.groups.reply, e.retry = replicagroup.Reply{}, false
	e.exec(`DELETE FROM transition_history WHERE target_id = $1 AND result = 'failure'`, d.group)
	e.settle(false, func() bool { return e.targets(d.group, next) })
	spec, _ := e.appliedTo(d.group)
	if spec.MaxSurge != 2 || spec.MaxUnavailable != 1 {
		t.Fatalf("steps of 3 = %d, %d, want 2, 1", spec.MaxSurge, spec.MaxUnavailable)
	}

	// A change of the count is passed on with the values made from it.
	e.exec(`UPDATE deployments SET replica_count = 5 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(d.group) == 5 })
	if spec, _ := e.appliedTo(d.group); spec.MaxSurge != 3 || spec.MaxUnavailable != 2 {
		t.Fatalf("steps of 5 = %d, %d, want 3, 2", spec.MaxSurge, spec.MaxUnavailable)
	}

	for _, blocked := range []struct {
		name string
		sets []reported
	}{
		{"not every one is ready", []reported{ready(next, 4)}},
		{"an earlier replica runs", []reported{ready(next, 5), {revision: d.current, state: replicagroup.ReplicaReady, n: 1, from: 300}}},
	} {
		e.observe(d.group, blocked.sets...)
		e.rounds(3)
		if e.depState(d.id) != "deploying" {
			t.Fatalf("%s: deployment = %s", blocked.name, e.depState(d.id))
		}
	}
	e.observe(d.group, ready(next, 5), reported{revision: d.current, state: replicagroup.ReplicaTerminating, n: 1, from: 300})
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	if got := e.text(`SELECT current_revision_id::text FROM replica_groups WHERE id = $1`, d.group); got != next.String() {
		t.Fatalf("current revision = %s, want %s", got, next)
	}
}

func TestARollingDeploymentOfAnEnvironmentGroupNotReadyInTimeAppliesTheEarlierRevisionAgain(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.served()
	next := e.next(d, d.current, deployment.StrategyRolling, `{"max_surge":{"count":1},"max_unavailable":{"count":0}}`)
	e.settle(false, func() bool { return e.targets(d.group, next) })
	// The surge is approved with the number while the revision is replaced.
	spec, _ := e.appliedTo(d.group)
	if want := 3 + int(spec.MaxSurge); e.approved(d.group) != want || spec.MaxSurge == 0 {
		t.Fatalf("approved = %d, surge = %d", e.approved(d.group), spec.MaxSurge)
	}
	e.observe(d.group, ready(d.current, 3), reported{revision: next, state: replicagroup.ReplicaPending, n: 1, reason: "ImagePullBackOff"})
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.depState(d.id) == "ready" && e.targets(d.group, d.current) })
	// The way back replaces replicas too, with the steps of the settings.
	e.rounds(2)
	if spec, _ := e.appliedTo(d.group); spec.MaxSurge != 1 || spec.MaxUnavailable != 0 || e.approved(d.group) != 4 {
		t.Fatalf("approved = %d, steps of the way back = %d, %d", e.approved(d.group), spec.MaxSurge, spec.MaxUnavailable)
	}
	if got := e.text(`SELECT result || ' ' || error_code FROM transition_history WHERE target_id = $1 AND to_state = 'rolling_back'`, d.id); got != "failure deploying_timeout" {
		t.Fatalf("history of the rollback = %q", got)
	}
	e.observe(d.group, ready(d.current, 3))
	// A report asked within the call timeout of the way back does not end the replacement.
	e.rounds(2)
	if e.approved(d.group) != 4 {
		t.Fatalf("approved = %d after a report within the call timeout, want 4", e.approved(d.group))
	}
	e.exec(`UPDATE runtime_objects SET observed = jsonb_set(observed, '{turned_at}', to_jsonb(now() - interval '1 minute'))
		WHERE external_kind = 'replica_group_runtime' AND external_id = $1::text`, d.group.String())
	e.observe(d.group, ready(d.current, 3))
	// No replica of another revision is left: nothing is replaced any more.
	e.settle(false, func() bool { return e.approved(d.group) == 3 })
	if got := e.text(`SELECT state || ' ' || reason FROM replicas WHERE replica_group_id = $1 AND revision_id = $2`, d.group, next); got != "terminated ImagePullBackOff" {
		t.Fatalf("replica of the failed revision = %q", got)
	}
}

// A first deployment that rolls back leaves nothing to run, so the environment deletes the group.
func TestAFirstDeploymentNotReadyInTimeIsDeletedFromItsEnvironment(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	if e.groupState(d.group) != "ready" {
		t.Fatalf("group = %s", e.groupState(d.group))
	}
	// The number stays held until the environment has none of the group.
	e.pass()
	if e.approved(d.group) != 3 {
		t.Fatalf("approved = %d before the deletion is confirmed", e.approved(d.group))
	}
	e.wantDeleted(d.group)
	if e.approved(d.group) != 0 {
		t.Fatalf("approved = %d after the deletion", e.approved(d.group))
	}
}

func TestACanaryOfAnEnvironmentGroupChangesNoReplicaWithTheRatio(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.served()
	settings := `{"step_weight": 25, "step_interval_seconds": 3600}`
	next := e.next(d, d.current, deployment.StrategyCanary, settings)
	e.settle(false, func() bool { tg := e.targetGroup(d.id); return tg != uuid.Nil && e.number(tg) == 3 })
	tg := e.targetGroup(d.id)
	// The apply changes no address: the replicas the environment reports and the ratio do.
	frontend := e.frontend(d.id)
	e.harness.applied(frontend)
	e.observe(tg, ready(next, 3))
	e.wantFrontend(frontend, "pending", "after the target group has serving replicas")
	e.settle(false, func() bool { return e.groupState(tg) == "ready" })
	e.rounds(3)
	applies, scales := len(e.groups.applied), e.groups.scales
	for _, want := range []int{25, 50} {
		e.harness.applied(frontend)
		e.exec(`UPDATE ingress_frontends SET changed_at = now() - interval '2 hours' WHERE id = $1`, frontend)
		e.harness.age(tg)
		e.round(false)
		e.wantFrontend(frontend, "pending", "after the ratio moves")
		if w := e.weight(tg); w != want || e.weight(d.group) != 100-want {
			t.Fatalf("weights = %d, %d, want %d, %d", w, e.weight(d.group), want, 100-want)
		}
		e.rounds(2)
	}
	if len(e.groups.applied) != applies || e.groups.scales != scales {
		t.Fatalf("applies = %d, scales = %d after the ratio changed, want %d, %d", len(e.groups.applied), e.groups.scales, applies, scales)
	}
	if e.number(d.group) != 3 || e.number(tg) != 3 {
		t.Fatalf("numbers = %d, %d, want 3, 3", e.number(d.group), e.number(tg))
	}
}

func TestABlueGreenOfAnEnvironmentGroupSwitchesOnceReadyAndDeletesTheEarlierGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.served()
	next := e.next(d, d.current, deployment.StrategyBlueGreen, `{"auto_promote": true}`)
	e.settle(false, func() bool { tg := e.targetGroup(d.id); return tg != uuid.Nil && e.number(tg) == 3 })
	tg := e.targetGroup(d.id)
	// A change of the count while the new group fills is passed on.
	e.exec(`UPDATE deployments SET replica_count = 4 WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.number(tg) == 4 })
	e.observe(tg, ready(next, 3))
	e.rounds(3)
	if e.weight(tg) != 0 || e.targetGroup(d.id) != tg {
		t.Fatalf("the requests moved before the new group was ready: weight %d", e.weight(tg))
	}
	e.observe(tg, ready(next, 4))
	e.settle(false, func() bool { return e.groupState(d.group) == "terminating" })
	if e.weight(tg) != 100 {
		t.Fatalf("weight of the new group = %d", e.weight(tg))
	}
	e.pass()
	e.age(d.group)
	e.pass()
	if e.number(d.group) != -1 || e.marks(d.group) != 0 {
		t.Fatalf("the earlier group: number = %d, marks = %d", e.number(d.group), e.marks(d.group))
	}
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
}

// A target put back to the current revision while the apply of the other one has no known result
// ends only after the environment took the current one again.
func TestATargetPutBackEndsOnlyAfterItIsAppliedAgain(t *testing.T) {
	t.Parallel()
	for name, replicas := range map[string]int{"three replicas": 3, "no replica": 0} {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			d := e.served()
			next := e.next(d, d.current, deployment.StrategyRolling, `{}`)
			e.retry = true
			e.groups.err = errors.New("no answer")
			e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupUnreached) > 0 })
			e.exec(`UPDATE transition_history SET attempts = 20, updated_at = now() WHERE target_id = $1 AND result = 'failure'`, d.group)
			calls := len(e.groups.applied)
			e.rounds(3)
			if len(e.groups.applied) != calls || !e.targets(d.group, next) {
				t.Fatalf("applies = %d, want %d: a failed call waits its backoff", len(e.groups.applied), calls)
			}
			e.exec(`UPDATE deployments SET target_revision_id = $2, replica_count = $3 WHERE id = $1`, d.id, d.current, replicas)
			e.rounds(3)
			if e.depState(d.id) != "deploying" {
				t.Fatalf("deployment = %s before the environment took the current revision", e.depState(d.id))
			}
			e.groups.err, e.retry = nil, false
			e.exec(`DELETE FROM transition_history WHERE target_id = $1 AND result = 'failure'`, d.group)
			e.settle(false, func() bool { return e.depState(d.id) == "ready" })
			if !e.targets(d.group, d.current) || e.number(d.group) != replicas {
				t.Fatalf("applied the current revision = %t, number = %d", e.targets(d.group, d.current), e.number(d.group))
			}
		})
	}
}

func TestARollbackAfterAnApplyWithNoKnownResultAppliesTheCurrentRevisionAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.served()
	next := e.next(d, d.current, deployment.StrategyRolling, `{}`)
	e.retry = true
	e.groups.err = errors.New("no answer")
	e.settle(false, func() bool { return e.failures(d.group, deployment.CodeGroupUnreached) > 0 })
	if !e.targets(d.group, next) {
		t.Fatal("the next revision was not sent")
	}
	e.groups.err = nil
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.depState(d.id) == "ready" && e.targets(d.group, d.current) })
}

// The same revision made the target again after its deletion was asked is applied at once, and
// the deletion listed before neither runs nor takes the group away.
func TestAGroupUsedAgainAfterItsDeletionWasAskedIsAppliedAtOnce(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	e.pass()
	due, err := e.store.DueGroupDeletions(e.ctx, 0, 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("due = %v, %v, want one", due, err)
	}
	if e.number(d.group) != -1 {
		t.Fatalf("number = %d after the deletion", e.number(d.group))
	}
	e.exec(`UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, d.id, d.current)
	e.settle(false, func() bool { return e.number(d.group) == 3 })

	if still, err := e.store.GroupDeletionDue(e.ctx, due[0]); err != nil || still {
		t.Fatalf("the earlier deletion is due = %t, %v", still, err)
	}
	// One already on its way when the group was applied again.
	calls := len(e.groups.applied)
	if err := e.store.RecordGroupDeletion(e.ctx, due[0], deployment.GroupDeletionGone); err != nil {
		t.Fatal(err)
	}
	e.settle(false, func() bool { return len(e.groups.applied) > calls })
	if e.marks(d.group) != 1 {
		t.Fatalf("marks = %d", e.marks(d.group))
	}
}

func TestABlueGreenOrCanaryOfAnEnvironmentGroupNotReadyInTimeKeepsThePrimaryGroup(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ strategy, settings string }{
		{deployment.StrategyBlueGreen, `{"auto_promote": true}`},
		{deployment.StrategyCanary, `{"step_weight": 25, "step_interval_seconds": 3600}`},
	} {
		t.Run(c.strategy, func(t *testing.T) {
			e := newEnvHarness(t, true)
			d := e.served()
			e.next(d, d.current, c.strategy, c.settings)
			e.settle(false, func() bool { tg := e.targetGroup(d.id); return tg != uuid.Nil && e.number(tg) == 3 })
			tg := e.targetGroup(d.id)
			e.timeOut(d.id)
			e.settle(false, func() bool { return e.groupState(tg) == "terminating" })
			e.pass()
			e.age(tg)
			e.pass()
			e.settle(false, func() bool { return e.depState(d.id) == "ready" })
			if e.number(tg) != -1 || e.marks(tg) != 0 || e.number(d.group) != 3 || e.weight(d.group) != 100 {
				t.Fatalf("target: number = %d, marks = %d; primary: number = %d, weight = %d",
					e.number(tg), e.marks(tg), e.number(d.group), e.weight(d.group))
			}
		})
	}
}

// receiving is whether each group of the address has a replica to receive requests. It pends the
// frontend, as only a pending one is read.
func (e *envHarness) receiving(frontend uuid.UUID) map[uuid.UUID]bool {
	e.t.Helper()
	e.exec(`UPDATE ingress_frontends SET state = 'pending' WHERE id = $1`, frontend)
	target, ok, err := e.store.AddressTarget(e.ctx, entity.NewFieldID[ingressfrontend.Kind](frontend))
	if err != nil || !ok {
		e.t.Fatalf("AddressTarget = %t, %v", ok, err)
	}
	out := map[uuid.UUID]bool{}
	for _, g := range target.Groups {
		out[g.ID] = g.Receiving
	}
	return out
}

// The target group of a deployment whose primary group runs sessions is run by the environment,
// and the address moves from one to the other.
func TestTheTargetGroupOfASessionDeploymentIsRunByTheEnvironment(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.newDeployed(deployment.StrategyBlueGreen, `{}`, 2)
	frontend := e.frontend(d.id)
	gateways := e.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ($1, 'public', 'external', 'a.example.com') RETURNING id`, "g"+tail())
	e.exec(`UPDATE ingress_frontends SET ingress_gateway_group_id = $2 WHERE id = $1`, frontend, gateways)
	next := e.activate(d.id, 2, deployment.StrategyBlueGreen, `{}`)
	e.complete(next)
	e.settle(false, func() bool { tg := e.targetGroup(d.id); return tg != uuid.Nil && e.number(tg) == 2 })
	tg := e.targetGroup(d.id)
	if n := e.count(`SELECT count(*) FROM sessions WHERE replica_id IN (SELECT id FROM replicas WHERE replica_group_id = $1)`, tg); n != 0 {
		t.Errorf("%d sessions of the target group, want none", n)
	}
	if e.marks(d.group) != 0 || e.sessions(d.id) != 2 {
		t.Errorf("primary group: marks = %d, sessions = %d, want 0, 2", e.marks(d.group), e.sessions(d.id))
	}
	if got := e.receiving(frontend); !got[d.group] || got[tg] {
		t.Fatalf("receiving before the target group serves = %v", got)
	}

	e.harness.applied(frontend)
	e.observe(tg, ready(next, 2))
	e.wantFrontend(frontend, "pending", "after the target group has serving replicas")
	if got := e.receiving(frontend); !got[d.group] || !got[tg] {
		t.Fatalf("receiving once the target group serves = %v", got)
	}
	e.settle(false, func() bool { return e.groupState(tg) == "ready" })
	if e.weight(d.group) != 100 || e.weight(tg) != 0 {
		t.Fatalf("weights before the switch = %d, %d", e.weight(d.group), e.weight(tg))
	}
	e.exec(`UPDATE replica_groups SET traffic_weight = 100, traffic_weight_changed_at = now() WHERE id = $1`, tg)
	e.settle(false, func() bool {
		return e.text(`SELECT primary_replica_group_id::text FROM deployments WHERE id = $1`, d.id) == tg.String()
	})
	// The session group ends once the address with the new ratio is written.
	e.harness.applied(frontend)
	e.settle(false, func() bool { return e.groupState(d.group) == "terminating" })
	e.exec(`UPDATE sessions SET state = 'terminated', terminated_at = now() WHERE replica_id IN (SELECT id FROM replicas WHERE replica_group_id = $1)`, d.group)
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	if e.groupState(d.group) != "terminated" || e.number(tg) != 2 {
		t.Fatalf("session group = %s, number of the new group = %d", e.groupState(d.group), e.number(tg))
	}
}

// appliedAny reports whether any content of the group was applied with the target revision.
func (e *envHarness) appliedAny(group, revision uuid.UUID) bool {
	for _, spec := range e.groups.applied {
		if spec.Group.UUID() == group && spec.Target.UUID() == revision {
			return true
		}
	}
	return false
}

// A revision the usage limits or its content keep from the environment does not end the
// replacement, which rolls back in time and leaves the current revision running.
func TestAReplacementThatIsNeverAppliedRollsBack(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		code  string
		block func(e *envHarness, next uuid.UUID)
	}{
		"past the usage limits": {code: deployment.CodeGroupLimit, block: func(e *envHarness, _ uuid.UUID) { e.limitCPU(3) }},
		"content not made": {code: deployment.CodeGroupCluster, block: func(e *envHarness, next uuid.UUID) {
			e.exec(`UPDATE deployment_revisions SET cluster_size = 2 WHERE id = $1`, next)
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnvHarness(t, true)
			e.retry = true
			d := e.served()
			next := e.next(d, d.current, deployment.StrategyRolling, `{}`)
			tc.block(e, next)
			e.settle(false, func() bool { return e.failures(d.group, tc.code) > 0 })
			e.observe(d.group, ready(d.current, 3))
			e.rounds(3)
			if e.groupState(d.group) != "deploying" || e.depState(d.id) != "deploying" {
				t.Fatalf("states = %s, %s, want deploying", e.groupState(d.group), e.depState(d.id))
			}
			e.timeOut(d.id)
			e.settle(false, func() bool { return e.depState(d.id) == "ready" })
			if got := e.text(`SELECT current_revision_id::text FROM replica_groups WHERE id = $1`, d.group); got != d.current.String() {
				t.Fatalf("current revision = %s, want %s", got, d.current)
			}
			if e.appliedAny(d.group, next) || e.number(d.group) != 3 || e.approved(d.group) != 3 {
				t.Fatalf("applied the next one %v, number = %d, approved = %d", e.appliedAny(d.group, next), e.number(d.group), e.approved(d.group))
			}
		})
	}
}

// A first deployment ends only once no replica of another revision runs.
func TestAFirstDeploymentWaitsForTheReplicasOfAnotherRevision(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	other := e.revision(d.id, 2)
	e.observe(d.group, ready(d.current, 3), ready(other, 1))
	e.rounds(3)
	if e.groupState(d.group) != "deploying" {
		t.Fatalf("group = %s with a replica of another revision", e.groupState(d.group))
	}
	e.observe(d.group, ready(d.current, 3))
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
}

// A scale during a replacement grows both revisions: 3 replicas of 4 cpu replaced by 10 of 1 cpu
// with a surge of 5 may run 10 old ones and 5 new ones.
func TestAReplacementWithMoreReplicasHoldsBothRevisionsGrown(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.exec(`UPDATE deployment_revision_resource_slots s SET quantity = 4 FROM resource_slot_types t
		WHERE t.id = s.resource_slot_type_id AND t.slot_name = 'cpu' AND s.deployment_revision_id = $1`, d.current)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.replace(d.id, d.group, d.current, 1)
	e.exec(`UPDATE deployments SET replica_count = 10, strategy_settings = '{"max_surge": {"count": 5}}' WHERE id = $1`, d.id)
	e.settle(false, func() bool { return e.approved(d.group) == 15 })

	owner := entity.NewID[entity.UserKind](e.owner)
	total, err := replicausage.New().Total(e.ctx, e.pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		t.Fatal(err)
	}
	cpu := ""
	for _, slot := range total.Slots {
		if slot.Name == "cpu" {
			cpu = slot.Quantity.RatString()
		}
	}
	if cpu != "45" || total.Replicas != 15 {
		t.Errorf("cpu = %s, replicas = %d, want 45 and 15", cpu, total.Replicas)
	}
}

// revertFrom is a deployment going back from a second revision whose replicas are still starting:
// its first revision asks first cpu, the second one second, with a surge of 5.
func (e *envHarness) revertFrom(first, second int) (deployed, uuid.UUID) {
	e.t.Helper()
	const cpu = `UPDATE deployment_revision_resource_slots s SET quantity = $2 FROM resource_slot_types t
		WHERE t.id = s.resource_slot_type_id AND t.slot_name = 'cpu' AND s.deployment_revision_id = $1`
	d := e.fresh()
	e.exec(cpu, d.current, first)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	e.observe(d.group, ready(d.current, 3))
	e.settle(false, func() bool { return e.depState(d.id) == "ready" })
	next := e.next(d, d.current, deployment.StrategyRolling, `{"max_surge":{"count":5}}`)
	e.exec(cpu, next, second)
	e.settle(false, func() bool { return e.targets(d.group, next) })
	e.observe(d.group, reported{revision: next, state: replicagroup.ReplicaPending, n: 3})
	return d, next
}

// heldCPU is what the replicas of the owner hold.
func (e *envHarness) heldCPU() (string, int64) {
	e.t.Helper()
	owner := entity.NewID[entity.UserKind](e.owner)
	total, err := replicausage.New().Total(e.ctx, e.pool, replicausage.Filter{Owner: &owner})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, slot := range total.Slots {
		if slot.Name == "cpu" {
			return slot.Quantity.RatString(), total.Replicas
		}
	}
	return "", total.Replicas
}

// A scale during a way back grows the replicas of the revision left behind too: 3 replicas of
// 4 cpu going back to 10 of 1 cpu with a surge of 5 may run 10 of the former and 5 of the latter.
func TestAWayBackWithMoreReplicasHoldsBothRevisions(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d, _ := e.revertFrom(1, 4)
	e.exec(`UPDATE deployments SET replica_count = 10 WHERE id = $1`, d.id)
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.targets(d.group, d.current) && e.approved(d.group) == 15 })
	if cpu, replicas := e.heldCPU(); cpu != "45" || replicas != 15 {
		t.Errorf("cpu = %s, replicas = %d, want 45 and 15", cpu, replicas)
	}
}

// A way back whose surge the limits refuse is applied at once with no surge.
func TestAWayBackPastTheLimitsWithItsSurgeRunsNone(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	d, _ := e.revertFrom(4, 1)
	e.limitCPU(20)
	e.timeOut(d.id)
	e.settle(false, func() bool { return e.targets(d.group, d.current) })
	if spec, _ := e.appliedTo(d.group); spec.MaxSurge != 0 || spec.MaxUnavailable < 1 || e.approved(d.group) != 3 {
		t.Errorf("approved = %d, steps = %d, %d, want 3 with no surge", e.approved(d.group), spec.MaxSurge, spec.MaxUnavailable)
	}
}
