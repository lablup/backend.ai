package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/app"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

func TestTheMetricsEndpointOfTheRevisionReachesTheReplicaGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	d := e.fresh()
	e.exec(`UPDATE deployment_revisions SET metrics_port = 9100, metrics_path = '/metrics' WHERE id = $1`, d.current)
	e.settle(false, func() bool { return e.number(d.group) == 3 })
	want := metricsendpoint.Endpoint{Port: 9100, Path: "/metrics"}
	for _, r := range e.groups.applied[len(e.groups.applied)-1].Revisions {
		if r.Metrics == nil || *r.Metrics != want {
			t.Errorf("metrics = %+v, want %+v", r.Metrics, want)
		}
	}
}

// An environment whose connection could not be made starts nothing for a group with no replica
// of a session, and keeps the sessions of one that runs as sessions.
func TestAnEnvironmentWithNoRuntimeStartsNoNewReplicaGroup(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	id := e.scan(`INSERT INTO execution_environments (name, kind) VALUES ('unbuilt', 'fake') RETURNING id`)
	e.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, e.rg, id)
	envID := entity.NewID[entity.ExecutionEnvironmentKind](id)
	group := entity.NewID[entity.ResourceGroupKind](e.rg)
	registration := executionenvironment.Registration{
		ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: envID, Name: "unbuilt", Kind: executionenvironment.KindFake},
		ClusterGroupID:       &group, Unavailable: "the credential is missing",
	}
	if err := e.reg.Sync(t.Context(), []executionenvironment.Registration{registration}); err == nil {
		t.Fatal("the environment was built")
	}

	fresh := e.fresh()
	e.settle(false, func() bool { return e.failures(fresh.group, deployment.CodeGroupUnreached) > 0 })
	e.rounds(3)
	replicas := func(group uuid.UUID) int {
		return e.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1 AND state IN ('creating', 'running')`, group)
	}
	if replicas(fresh.group) != 0 || e.sessions(fresh.id) != 0 || e.marks(fresh.group) != 0 || len(e.groups.applied) != 0 {
		t.Errorf("replicas = %d, sessions = %d, marks = %d, applies = %d, want none",
			replicas(fresh.group), e.sessions(fresh.id), e.marks(fresh.group), len(e.groups.applied))
	}

	running := e.newDeployed(deployment.StrategyRolling, `{}`, 2)
	e.copyContent(fresh.current, running.current)
	e.exec(`UPDATE deployments SET replica_count = 3 WHERE id = $1`, running.id)
	e.exec(`UPDATE replica_groups SET desired_current_replica_count = 3 WHERE id = $1`, running.group)
	e.settle(false, func() bool { return replicas(running.group) == 3 })

	registration.Unavailable = ""
	if err := e.reg.Sync(t.Context(), []executionenvironment.Registration{registration}); err != nil {
		t.Fatal(err)
	}
	built, ok := e.reg.Lookup(envID)
	if !ok {
		t.Fatal("the environment is not built")
	}
	built.Env.(*environment.FakeEnvironment).SetReplicaGroups(e.groups, executionenvironment.Capabilities{PlacesReplicas: true})
	e.expire(fresh.group)
	e.settle(false, func() bool { return e.number(fresh.group) == 3 })
	if n := e.sessions(fresh.id); n != 0 {
		t.Errorf("%d sessions, want none", n)
	}
}

type twoPlacing struct {
	ids []entity.ExecutionEnvironmentID
}

func (p twoPlacing) ReplicaEnvironments() (executionenvironment.ReplicaEnvironments, bool) {
	return executionenvironment.ReplicaEnvironments{Placing: p.ids, Built: p.ids}, true
}

// An environment that does not answer holds the groups of a call that ran out of time, which
// stay candidates: they leave room for those of another environment.
func TestTheGroupsOfOneEnvironmentLeaveRoomForThoseOfAnother(t *testing.T) {
	t.Parallel()
	envs := twoPlacing{ids: []entity.ExecutionEnvironmentID{
		entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())),
		entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())),
	}}
	h := newHarnessCollab(t, workerdeployment.Collaborators{
		Sessions: fakeSessions{}, Contents: limitContents{workersession.NewReplicaSessions()}, Environments: envs,
	})
	for _, id := range envs.ids {
		h.exec(`INSERT INTO execution_environments (id, name, kind) VALUES ($1, $2, 'fake')`, id, "env"+tail())
	}
	h.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, h.rg, envs.ids[0])
	profile := h.scan(`SELECT scheduling_profile_id FROM resource_groups WHERE id = $1`, h.rg)
	other := h.scan(`INSERT INTO resource_groups (name, scheduling_profile_id, execution_environment_id) VALUES ($1, $2, $3) RETURNING id`,
		"rg"+tail(), profile, envs.ids[1])
	group := func(rg uuid.UUID) deployment.ReplicaGroupID {
		d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
		h.exec(`UPDATE deployments SET replica_count = 1, resource_group_id = $2 WHERE id = $1`, d.id, rg)
		h.exec(`UPDATE replica_groups SET current_revision_id = $2, desired_current_replica_count = 1 WHERE id = $1`, d.group, d.current)
		return entity.NewID[deployment.ReplicaGroupKind](d.group)
	}
	first := []deployment.ReplicaGroupID{group(h.rg), group(h.rg), group(h.rg)}
	second := group(other)

	var in deployment.Scan[deployment.ReplicaGroupKind]
	in.Limit = 2
	got, err := h.store.ApplyCandidates(h.ctx, deployment.GroupReady, in)
	if err != nil {
		t.Fatal(err)
	}
	if want := []deployment.ReplicaGroupID{first[0], second}; !slices.Equal(got, want) {
		t.Errorf("candidates = %v, want %v", got, want)
	}
	plans, err := h.store.PlanApplies(h.ctx, deployment.GroupReady, []deployment.ReplicaGroupID{first[1], second}, envs.ids[:1])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plans.Held, first[1:2]) || len(plans.Applies) != 1 || plans.Applies[0].Spec.Group != second {
		t.Errorf("held = %v, applies = %+v, want the group of the other environment alone applied", plans.Held, plans.Applies)
	}
}

// With more environments than the limit, each of them is picked in some call.
func TestEveryEnvironmentGetsATurn(t *testing.T) {
	t.Parallel()
	var ids []entity.ExecutionEnvironmentID
	for range 3 {
		ids = append(ids, entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())))
	}
	h := newHarnessCollab(t, workerdeployment.Collaborators{
		Sessions: fakeSessions{}, Contents: limitContents{workersession.NewReplicaSessions()}, Environments: twoPlacing{ids: ids},
	})
	profile := h.scan(`SELECT scheduling_profile_id FROM resource_groups WHERE id = $1`, h.rg)
	want := map[deployment.ReplicaGroupID]bool{}
	for _, id := range ids {
		h.exec(`INSERT INTO execution_environments (id, name, kind) VALUES ($1, $2, 'fake')`, id, "env"+tail())
		rg := h.scan(`INSERT INTO resource_groups (name, scheduling_profile_id, execution_environment_id) VALUES ($1, $2, $3) RETURNING id`,
			"rg"+tail(), profile, id)
		d := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
		h.exec(`UPDATE deployments SET replica_count = 1, resource_group_id = $2 WHERE id = $1`, d.id, rg)
		h.exec(`UPDATE replica_groups SET current_revision_id = $2, desired_current_replica_count = 1 WHERE id = $1`, d.group, d.current)
		want[entity.NewID[deployment.ReplicaGroupKind](d.group)] = true
	}
	// A start at random leaves one out of 60 calls with a chance below 1e-10.
	for range 60 {
		got, err := h.store.ApplyCandidates(h.ctx, deployment.GroupReady, deployment.Scan[deployment.ReplicaGroupKind]{
			Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 {
			t.Fatalf("candidates = %v, want one", got)
		}
		delete(want, got[0])
	}
	if len(want) != 0 {
		t.Errorf("never picked: %v", want)
	}
}

// The first read of the registered environments wakes the replica groups: no group is a
// candidate before it.
func TestTheFirstReadOfTheEnvironmentsWakesTheReplicaGroups(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Release)
	if _, err := conn.Exec(t.Context(), "LISTEN "+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	c, err := app.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder", Environments: &app.EnvironmentsOptions{AllowFake: true},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		note, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatalf("no wake-up of the replica groups: %v", err)
		}
		if note.Payload == string(deployment.ReplicaGroupKind{}.Type()) {
			return
		}
	}
}

// An environment given to the resource group and not read yet starts nothing, and a resource
// group with no environment keeps starting sessions.
func TestAnEnvironmentNotReadYetStartsNothing(t *testing.T) {
	t.Parallel()
	e := newEnvHarness(t, true)
	e.retry = true
	id := e.scan(`INSERT INTO execution_environments (name, kind) VALUES ('later', 'fake') RETURNING id`)
	e.exec(`UPDATE resource_groups SET execution_environment_id = $2 WHERE id = $1`, e.rg, id)
	fresh := e.fresh()
	e.settle(false, func() bool { return e.failures(fresh.group, deployment.CodeGroupUnreached) > 0 })
	e.rounds(3)
	if n := e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1`, fresh.id); n != 0 {
		t.Errorf("%d replicas, want none", n)
	}
	e.exec(`UPDATE resource_groups SET execution_environment_id = NULL WHERE id = $1`, e.rg)
	e.expire(fresh.group)
	e.settle(false, func() bool {
		return e.count(`SELECT count(*) FROM replicas WHERE deployment_id = $1 AND runtime_id IS NULL`, fresh.id) == 3
	})
}
