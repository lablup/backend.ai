package environment_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

const watchLimit = 10 * time.Second

// cached is the Environment of one build: it is synced while its watch runs, as a cache of a
// cluster is. It tells a resync and a change of target, and counts its writes as maintenance.
type cached struct {
	*environment.FakeEnvironment
	target                  entity.RuntimeID
	synced                  atomic.Bool
	changed                 func(entity.RuntimeID)
	resynced                func()
	watching, unwatched     chan struct{}
	maintaining, unattended chan struct{}
}

func (c *cached) Synced() bool { return c.synced.Load() }

func (c *cached) Notify(changed func(entity.RuntimeID), resynced func()) {
	c.changed, c.resynced = changed, resynced
}

func (c *cached) Routine() routine.Routine { return cachedWatch{c} }

func (c *cached) Maintenance() routine.Routine {
	return watchRoutine{started: c.maintaining, stopped: c.unattended}
}

type cachedWatch struct{ c *cached }

func (cachedWatch) Name() string { return "cached watch" }

func (w cachedWatch) Run(ctx context.Context) error {
	w.c.synced.Store(true)
	defer w.c.synced.Store(false)
	w.c.resynced()
	w.c.changed(w.c.target)
	w.c.watching <- struct{}{}
	<-ctx.Done()
	close(w.c.unwatched)
	return nil
}

// cachedFactory builds a cached for each Build, over one cluster.
type cachedFactory struct {
	cluster *environment.FakeEnvironment
	built   chan *cached
}

func (cachedFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (f cachedFactory) Build(context.Context, executionenvironment.Registration) (environment.Environment, error) {
	c := &cached{
		FakeEnvironment: f.cluster, target: entity.RuntimeID{Type: entity.KernelKind{}.FieldType(), UUID: uuid.Must(uuid.NewV7())},
		watching: make(chan struct{}, 1), unwatched: make(chan struct{}),
		maintaining: make(chan struct{}, 1), unattended: make(chan struct{}),
	}
	f.built <- c
	return c, nil
}

type sink struct {
	changes  chan executionenvironment.Change
	resynced chan entity.ExecutionEnvironmentID
}

func (s sink) Changed(c executionenvironment.Change)      { s.changes <- c }
func (s sink) Resynced(env entity.ExecutionEnvironmentID) { s.resynced <- env }

// server is the registry and the watches of one worker.
type server struct {
	reg   *environment.Registry
	built chan *cached
	sink  sink
	ticks chan time.Time
}

func newServer(t *testing.T) server {
	t.Helper()
	s := server{
		built: make(chan *cached, 4), ticks: make(chan time.Time),
		sink: sink{changes: make(chan executionenvironment.Change, 4), resynced: make(chan entity.ExecutionEnvironmentID, 4)},
	}
	var err error
	factory := cachedFactory{cluster: environment.NewFakeEnvironment("env"), built: s.built}
	s.reg, err = environment.NewRegistry(environment.Options{Concurrency: 1}, nil, factory)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (s server) register(t *testing.T, regs ...executionenvironment.Registration) {
	t.Helper()
	if err := s.reg.Sync(t.Context(), regs); err != nil {
		t.Fatal(err)
	}
}

// watch runs the watches of the server until the test ends.
func (s server) watch(t *testing.T) {
	t.Helper()
	w, err := environment.NewWatches(s.reg, s.sink, tickClock{ticks: s.ticks}, watchOptions())
	if err != nil {
		t.Fatal(err)
	}
	g, _ := routine.NewGroup(t.Context())
	g.Go(w)
	t.Cleanup(func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	})
}

// match returns after the watches have matched the registry as it is now.
func (s server) match(t *testing.T) {
	t.Helper()
	// The clock is taken between two matches, so the second send follows a whole match.
	for range 2 {
		select {
		case s.ticks <- time.Time{}:
		case <-time.After(watchLimit):
			t.Fatal("the watches do not wait for the next match")
		}
	}
}

func receive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(watchLimit):
		t.Fatalf("%s did not happen", what)
		panic("unreachable")
	}
}

func TestEveryServerAnswersFromItsOwnWatchWithoutTheLease(t *testing.T) {
	s := newServer(t)
	id := newID()
	s.register(t, registration(id, "env", newGroupID()))
	env := receive(t, s.built, "the build")
	sessions, networks := environment.NewSessionRouter(s.reg), environment.NewNetworkRouter(s.reg)
	groups, addresses := environment.NewReplicaGroupRouter(s.reg), environment.NewAppAddressRouter(s.reg)
	kernel := []session.KernelTarget{{Name: "k", EnvironmentID: &id}}
	net := []network.Target{{Name: "n"}}
	group := []replicagroup.ReplicaGroupID{entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))}

	if got, err := sessions.Observe(t.Context(), kernel); err != nil || len(got) != 0 {
		t.Fatalf("kernels before the watch = %v, %v, want none", got, err)
	}
	if got, err := networks.Observe(t.Context(), net); err != nil || len(got) != 0 {
		t.Fatalf("networks before the watch = %v, %v, want none", got, err)
	}
	if _, err := groups.Observe(t.Context(), id, group); err == nil {
		t.Fatal("the replica groups answered before the watch")
	}
	if addresses.Synced(&id) {
		t.Fatal("the addresses are synced before the watch")
	}

	s.watch(t)
	receive(t, env.watching, "the watch")
	if got, err := sessions.Observe(t.Context(), kernel); err != nil || len(got) != 1 {
		t.Errorf("kernels = %v, %v, want one report", got, err)
	}
	if got, err := networks.Observe(t.Context(), net); err != nil || len(got) != 1 {
		t.Errorf("networks = %v, %v, want one report", got, err)
	}
	if _, err := groups.Observe(t.Context(), id, group); err != nil {
		t.Errorf("replica groups: %v", err)
	}
	if !addresses.Synced(&id) {
		t.Error("the addresses are not synced")
	}
	if got := receive(t, s.sink.resynced, "the resync"); got != id {
		t.Errorf("resynced %v, want %v", got, id)
	}
	want := executionenvironment.Change{Environment: id, Target: env.target}
	if got := receive(t, s.sink.changes, "the change"); got != want {
		t.Errorf("changed %v, want %v", got, want)
	}
	if len(env.maintaining) != 0 {
		t.Error("a server without the lease ran the maintenance")
	}
}

// The job of the lease runs the maintenance alone, and its end leaves the watch running.
func TestTheEndOfTheLeaseJobStopsTheMaintenanceAndNotTheWatch(t *testing.T) {
	s := newServer(t)
	id := newID()
	s.register(t, registration(id, "env", newGroupID()))
	env := receive(t, s.built, "the build")
	s.watch(t)
	receive(t, env.watching, "the watch")
	nodes, err := environment.NewNodeReport(s.reg, &termReporter{}, stepClock{}, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	g, _ := routine.NewGroup(t.Context())
	g.Go(nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(id), Holder: "w", Term: 1}))
	receive(t, env.maintaining, "the maintenance")
	g.Stop()
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	receive(t, env.unattended, "the end of the maintenance")
	s.match(t)
	if !env.Synced() {
		t.Fatal("the watch stopped with the job of the lease")
	}
}

func TestTheWatchesFollowTheRegisteredEnvironments(t *testing.T) {
	s := newServer(t)
	s.watch(t)
	id := newID()
	reg := registration(id, "env", newGroupID())
	s.register(t, reg)
	s.match(t)
	first := receive(t, s.built, "the build")
	receive(t, first.watching, "the watch of a new environment")

	// A rotated credential builds the environment again.
	reg.CredentialUpdatedAt = reg.CredentialUpdatedAt.Add(time.Second)
	s.register(t, reg)
	second := receive(t, s.built, "the second build")
	s.match(t)
	receive(t, first.unwatched, "the end of the watch of the replaced environment")
	receive(t, second.watching, "the watch of the new environment")

	s.register(t)
	s.match(t)
	receive(t, second.unwatched, "the end of the watch of the removed environment")
}

// The set of the leases asks for the names once, not again after an interval that finds the
// registry not read yet.
func TestTheLeaseNamesWaitForTheFirstReadOfTheEnvironments(t *testing.T) {
	s := newServer(t)
	nodes, err := environment.NewNodeReport(s.reg, &termReporter{}, stepClock{}, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	// The context of a test that ended is done.
	var ctx context.Context
	t.Run("ended", func(t *testing.T) { ctx = t.Context() })
	if got, err := nodes.LeaseNames(ctx); err == nil {
		t.Fatalf("names before the first read = %v, want the error of the context", got)
	}
	id := newID()
	s.register(t, registration(id, "env", newGroupID()))
	s.register(t, registration(id, "env", newGroupID()))
	got, err := nodes.LeaseNames(t.Context())
	if err != nil || len(got) != 1 || got[0] != executionenvironment.LeaseName(id) {
		t.Fatalf("names = %v, %v", got, err)
	}
}

func watchOptions() environment.WatchesOptions {
	return environment.WatchesOptions{Interval: time.Second, RetryBase: time.Second, RetryMax: time.Minute, StopTimeout: 100 * time.Millisecond}
}

// stuck is a watched environment whose routine does not end with its context, as one waiting
// for a cluster that does not answer.
type stuck struct {
	*environment.FakeEnvironment
	release chan struct{}
	started chan struct{}
}

func (s stuck) Routine() routine.Routine { return stuckWatch(s) }

type stuckWatch stuck

func (stuckWatch) Name() string { return "stuck watch" }

func (s stuckWatch) Run(context.Context) error {
	s.started <- struct{}{}
	<-s.release
	return nil
}

// byName builds the environment of the name of the registration.
type byName map[string]environment.Environment

func (byName) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (b byName) Build(_ context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	return b[reg.Name], nil
}

func TestAnEnvironmentThatDoesNotStopHoldsUpNeitherTheOthersNorTheShutdown(t *testing.T) {
	hung := stuck{FakeEnvironment: environment.NewFakeEnvironment("hung"), release: make(chan struct{}), started: make(chan struct{}, 1)}
	t.Cleanup(func() { close(hung.release) })
	other := watched{FakeEnvironment: environment.NewFakeEnvironment("other"), started: make(chan struct{}, 1)}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, nil, byName{"hung": hung, "other": other})
	if err != nil {
		t.Fatal(err)
	}
	group := newGroupID()
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(newID(), "hung", group)}); err != nil {
		t.Fatal(err)
	}
	ticks := make(chan time.Time)
	w, err := environment.NewWatches(reg, sink{}, tickClock{ticks: ticks}, watchOptions())
	if err != nil {
		t.Fatal(err)
	}
	g, _ := routine.NewGroup(t.Context())
	g.Go(w)
	receive(t, hung.started, "the watch of the hung environment")

	// The hung environment is removed and another added.
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(newID(), "other", group)}); err != nil {
		t.Fatal(err)
	}
	select {
	case ticks <- time.Time{}:
	case <-time.After(watchLimit):
		t.Fatal("the watches do not wait for the next match")
	}
	receive(t, other.started, "the watch of the other environment")

	g.Stop()
	ctx, cancel := context.WithTimeout(t.Context(), watchLimit)
	defer cancel()
	if err := g.WaitContext(ctx); err != nil {
		t.Fatalf("the watches did not stop: %v", err)
	}
}

// watched is a Watcher that tells when its watch starts.
type watched struct {
	*environment.FakeEnvironment
	started chan struct{}
}

func (w watched) Routine() routine.Routine { return startedWatch(w) }

type startedWatch watched

func (startedWatch) Name() string { return "started watch" }

func (s startedWatch) Run(ctx context.Context) error {
	s.started <- struct{}{}
	<-ctx.Done()
	return nil
}
