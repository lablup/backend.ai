package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/worker/environment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

// labelled is the harness with the replica Machine that labels the Pods of a fake environment.
type labelled struct {
	*harness
	env *environment.FakeEnvironment
	// during runs inside the next write of a label.
	during func()
	router *environment.AppAddressRouter
	pass   func()
	dep    uuid.UUID
	// replicas are the running replicas and kernels their main kernels.
	replicas []uuid.UUID
	kernels  []string
}

func (l *labelled) LabelReplica(ctx context.Context, env *entity.ExecutionEnvironmentID, replica appaddress.Replica) (appaddress.Reply, error) {
	if f := l.during; f != nil {
		l.during = nil
		f()
	}
	return l.router.LabelReplica(ctx, env, replica)
}

// newLabelled makes two running replicas with a grace period of an hour, each with its main
// kernel in the fake environment.
func newLabelled(t *testing.T) *labelled {
	t.Helper()
	h := newHarness(t)
	env := environment.NewFakeEnvironment("default")
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, env, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(h.ctx, nil); err != nil {
		t.Fatal(err)
	}
	l := &labelled{harness: h, env: env, router: environment.NewAppAddressRouter(reg)}
	m, err := replicamachine.New(h.store, nil, l)
	if err != nil {
		t.Fatal(err)
	}
	l.pass = func() { runMachine(h, m) }
	d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	h.settle(true, func() bool { return h.depState(d.id) == "ready" })
	l.dep = d.id
	h.exec(`UPDATE deployment_revisions SET termination_grace_period = 3600 WHERE id = $1`, d.current)
	agent := h.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ('agent-'||gen_random_uuid()::text, $1, '1', 'x86_64') RETURNING id`, h.rg)
	rows, err := h.pool.Query(h.ctx, `SELECT id FROM replicas WHERE deployment_id = $1 AND state = 'running' ORDER BY id LIMIT 2`, d.id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		l.replicas = append(l.replicas, id)
	}
	if rows.Err() != nil || len(l.replicas) != 2 {
		t.Fatalf("running replicas = %d, %v", len(l.replicas), rows.Err())
	}
	for _, replica := range l.replicas {
		kernel := h.scan(`WITH s AS (SELECT id FROM sessions WHERE replica_id = $1),
			g AS (INSERT INTO kernel_groups (id, session_id, role, replica_count, image_name, architecture)
				SELECT gen_random_uuid(), s.id, 'main', 1, 'img', 'x86_64' FROM s RETURNING id, session_id)
			INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, agent_id, state, state_changed_at, updated_at)
			SELECT gen_random_uuid(), g.session_id, g.id, 1, 0, 'main1', $2, 'running', now(), now() FROM g RETURNING id`, replica, agent)
		request := session.KernelRequest{Name: kernel.String(), ClusterRole: sessiontemplate.MainRole}
		if _, err := env.Kernel.CreateKernel(h.ctx, request); err != nil {
			t.Fatal(err)
		}
		l.kernels = append(l.kernels, kernel.String())
	}
	return l
}

// receiving reports the label of the Pod and the recorded one of the replica i.
func (l *labelled) receiving(i int) (bool, string) {
	l.t.Helper()
	got, ok := l.env.AppAddress.Replica(l.kernels[i])
	record := l.text(`SELECT COALESCE((SELECT observed_state FROM runtime_objects WHERE external_kind = 'traffic_label' AND external_id = $1::text), '')`, l.replicas[i])
	return ok && got.Receiving, record
}

func (l *labelled) wantLabel(i int, receiving bool, record string) {
	l.t.Helper()
	if got, rec := l.receiving(i); got != receiving || rec != record {
		l.t.Fatalf("replica %d: label %v, record %q, want %v, %q", i, got, rec, receiving, record)
	}
}

// stop begins the termination of the replica i, long enough ago for its grace period.
func (l *labelled) stop(i int) {
	l.t.Helper()
	l.exec(`UPDATE replicas SET state = 'terminating', traffic = 'inactive', state_changed_at = now() - interval '3 hours' WHERE id = $1`, l.replicas[i])
}

// ended reports whether the session of the replica i was asked to end.
func (l *labelled) ended(i int) bool {
	l.t.Helper()
	return l.count(`SELECT count(*) FROM sessions WHERE replica_id = $1 AND state <> 'terminated'`, l.replicas[i]) == 0
}

func TestAReplicaIsLabelledAndItsGraceCountsFromTheLabel(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.pass()
	l.wantLabel(0, true, "receiving")
	l.wantLabel(1, true, "receiving")

	l.stop(0)
	l.pass()
	l.wantLabel(0, false, "not_receiving")
	l.wantLabel(1, true, "receiving")
	l.pass()
	if l.ended(0) {
		t.Fatal("the grace period did not count from the label")
	}
	l.exec(`UPDATE runtime_objects SET observed_at = now() - interval '2 hours' WHERE external_kind = 'traffic_label'`)
	l.pass()
	if !l.ended(0) || l.ended(1) {
		t.Fatalf("ended = %v, %v, want the stopped replica only", l.ended(0), l.ended(1))
	}
}

func TestALabelThatFailsIsTriedAgainAndHoldsTheReplica(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.pass()
	l.retry = true
	l.stop(0)
	l.env.AppAddress.FailNext(errors.New("unreachable"))
	l.pass()
	l.wantLabel(0, true, "writing_not_receiving")
	l.pass()
	if l.ended(0) {
		t.Fatal("a replica that is still labelled ended")
	}
	l.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE phase = 'label_traffic'`)
	l.pass()
	l.wantLabel(0, false, "not_receiving")
}

func TestALabelThatKeepsFailingStopsHoldingTheReplica(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.pass()
	l.retry = true
	l.stop(0)
	pass := func() {
		// The environment stays unreachable.
		l.env.AppAddress.FailNext(errors.New("unreachable"))
		l.pass()
	}
	pass()
	l.exec(`UPDATE transition_history SET created_at = created_at - interval '65 minutes' WHERE target_id = $1`, l.replicas[0])
	pass()
	if l.ended(0) {
		t.Fatal("the replica ended before the give up time and the grace period passed")
	}
	l.exec(`UPDATE transition_history SET created_at = created_at - interval '1 hour' WHERE target_id = $1`, l.replicas[0])
	pass()
	if !l.ended(0) {
		t.Fatal("a label that keeps failing holds the replica")
	}
}

func TestATrafficChangeDuringAWriteIsWrittenAgain(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.during = func() {
		l.exec(`UPDATE replicas SET state = 'terminating', traffic = 'inactive', state_changed_at = now() WHERE deployment_id = $1`, l.dep)
	}
	l.pass()
	l.pass()
	l.wantLabel(0, false, "not_receiving")
	l.wantLabel(1, false, "not_receiving")
}

func TestAReplicaWithNoPodOrNoRecordIsLabelled(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.pass()
	// A replica of an earlier version has no record.
	l.exec(`DELETE FROM runtime_objects WHERE external_kind = 'traffic_label'`)
	l.pass()
	l.wantLabel(0, true, "receiving")
	l.stop(0)
	l.env.Kernel.Disappear(l.kernels[0])
	l.pass()
	l.wantLabel(0, false, "not_receiving")
}

// The write of a running replica is held while the replica stops and the terminating side
// runs: the replica does not end while that write may still label its Pod.
func TestAWriteInFlightHoldsTheTerminationOfItsReplica(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.exec(`UPDATE deployment_revisions SET termination_grace_period = 0 WHERE deployment_id = $1`, l.dep)
	l.during = func() {
		l.stop(0)
		l.stop(1)
		l.pass()
		l.pass()
		if l.ended(0) {
			t.Error("the replica ended while a write of its label was in flight")
		}
	}
	l.pass()
	l.pass()
	l.pass()
	l.wantLabel(0, false, "not_receiving")
	if !l.ended(0) || !l.ended(1) {
		t.Fatalf("ended = %v, %v, want both", l.ended(0), l.ended(1))
	}
}

// A worker that stopped between a write and its record leaves writing: it holds a stopped
// replica until the write has timed out.
func TestAnUnconfirmedWriteHoldsAStoppedReplicaUntilItTimesOut(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	l.pass()
	l.exec(`UPDATE runtime_objects SET observed_state = 'writing', observed_at = now() WHERE external_kind = 'traffic_label'`)
	// The write of the stopped replica has not timed out however slow the machine is. A report
	// not newer than observed_at is dropped, so the running replica keeps the time of now.
	l.exec(`UPDATE runtime_objects SET observed_at = now() + interval '1 hour' WHERE external_kind = 'traffic_label' AND external_id = $1::text`, l.replicas[0])
	l.stop(0)
	l.pass()
	l.wantLabel(0, true, "writing")
	// The running replica is written again.
	l.wantLabel(1, true, "receiving")
	l.exec(`UPDATE runtime_objects SET observed_at = now() - interval '1 minute' WHERE external_kind = 'traffic_label' AND observed_state = 'writing'`)
	l.pass()
	l.wantLabel(0, false, "not_receiving")
}

// A worker that stops between a write and its record leaves the label of the Pod apart from the
// record. The traffic returns to what it was before the write, and the Pod is labelled again.
func TestALabelWrittenAndNotRecordedIsWrittenAgainWhenTheTrafficReturns(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]bool{"receiving again": true, "not receiving again": false} {
		t.Run(name, func(t *testing.T) {
			l := newLabelled(t)
			traffic := func(receiving bool) {
				l.exec(`UPDATE replicas SET traffic = CASE WHEN $2 THEN 'active' ELSE 'inactive' END WHERE id = $1`, l.replicas[0], receiving)
			}
			// A running replica that takes no traffic and was never labelled gets no record.
			first := map[bool]string{true: "receiving", false: ""}
			record := map[bool]string{true: "receiving", false: "not_receiving"}
			traffic(before)
			l.pass()
			l.wantLabel(0, before, first[before])

			traffic(!before)
			id := entity.NewID[deployment.ReplicaKind](l.replicas[0])
			label, ok, err := l.store.BeginLabel(l.ctx, deployment.ReplicaRunning, id)
			if err != nil || !ok {
				t.Fatal(ok, err)
			}
			write := appaddress.Replica{Kernel: label.Kernel, Group: label.GroupID, Receiving: label.Receiving}
			if _, err := l.LabelReplica(l.ctx, label.EnvironmentID, write); err != nil {
				t.Fatal(err)
			}
			// The write has not timed out however slow the machine is.
			l.exec(`UPDATE runtime_objects SET observed_at = now() + interval '1 hour' WHERE external_kind = 'traffic_label' AND external_id = $1::text`, l.replicas[0])
			traffic(before)
			l.pass()
			if got, _ := l.receiving(0); got == before {
				t.Fatal("the label was written while the other write may still reach the Pod")
			}
			l.exec(`UPDATE runtime_objects SET observed_at = now() - interval '1 minute' WHERE external_kind = 'traffic_label' AND external_id = $1::text`, l.replicas[0])
			l.pass()
			l.wantLabel(0, before, record[before])
		})
	}
}

// A worker that lost the lease records its write late, after the next one began its own.
func TestALateRecordDoesNotOverwriteTheMarkOfAnotherWrite(t *testing.T) {
	t.Parallel()
	l := newLabelled(t)
	id := entity.NewID[deployment.ReplicaKind](l.replicas[0])
	begin := func() deployment.TrafficLabel {
		t.Helper()
		label, ok, err := l.store.BeginLabel(l.ctx, deployment.ReplicaRunning, id)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return label
	}
	record := func(label deployment.TrafficLabel, failed string, want bool) {
		t.Helper()
		got, err := l.store.RecordLabel(l.ctx, deployment.ReplicaRunning, label, failed)
		if err != nil || got != want {
			t.Fatalf("recorded = %v, %v, want %v", got, err, want)
		}
	}
	late := begin()
	next := begin()
	record(late, "", false)
	record(late, "unreachable", false)
	l.wantLabel(0, false, "writing")
	record(next, "", true)
	l.wantLabel(0, false, "receiving")
}
