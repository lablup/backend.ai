package environment_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// stepClock is a clock whose After never fires: the node job reports once and waits.
type stepClock struct{}

func (stepClock) Now() time.Time                       { return time.Unix(0, 0) }
func (stepClock) After(time.Duration) <-chan time.Time { return nil }

// termReporter stores the writes it accepts and refuses one under a term below the current one,
// as the store does.
type termReporter struct {
	mu      sync.Mutex
	current int64
	writes  []agent.EnvironmentWrite
	reports []agent.Report
}

func (r *termReporter) ReportFromEnvironment(_ context.Context, w agent.EnvironmentWrite, rep agent.Report) (agent.ReportResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if w.Lease.Term < r.current {
		return agent.ReportResult{}, agent.StaleLease(w.Lease)
	}
	r.writes = append(r.writes, w)
	r.reports = append(r.reports, rep)
	return agent.ReportResult{Registered: true, Applied: true}, nil
}

func runOnce(t *testing.T, f fixture, rep *termReporter, term int64) error {
	t.Helper()
	nodes, err := environment.NewNodeReport(f.reg, rep, stepClock{}, environment.NodeOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	job := nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(f.aID), Holder: "w", Term: term})
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	return job.Run(ctx)
}

func TestTheNodesOfAnEnvironmentAreReportedUnderItsLeaseAndResourceGroup(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetNodes(agent.Report{
		Name: executionenvironment.ClusterAgentName("env-a", "n1"), Status: agent.StatusAlive,
		Architecture: "x86_64", Version: "k8s",
	})
	rep := &termReporter{}
	if err := runOnce(t, f, rep, 3); err != nil {
		t.Fatalf("the job = %v, want nil when its context ends", err)
	}
	if len(rep.writes) != 1 || rep.writes[0].Environment != f.aID || rep.writes[0].Lease.Term != 3 || rep.writes[0].ResourceGroup != f.groupID {
		t.Fatalf("writes = %+v, want one under the environment and term 3", rep.writes)
	}
	if rep.reports[0].Name != "env-a_n1" {
		t.Fatalf("report = %+v", rep.reports[0])
	}
}

func TestAWriteUnderAnOldTermIsLoggedAndNothingIsStored(t *testing.T) {
	f := fakeRegistry(t, 4)
	rep := &termReporter{current: 5}
	if err := runOnce(t, f, rep, 4); err != nil {
		t.Fatalf("the job under term 4 with term 5 current = %v, want nil: the lease routine ends the job", err)
	}
	if len(rep.writes) != 0 {
		t.Fatalf("writes = %+v, want none", rep.writes)
	}
}

func TestAFailedNodeDoesNotStopTheOtherNodes(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetNodes(
		agent.Report{Name: "env-a_bad", Status: agent.StatusAlive, Architecture: "x86_64", Version: "k8s"},
		agent.Report{Name: "env-a_good", Status: agent.StatusAlive, Architecture: "x86_64", Version: "k8s"},
	)
	rep := &failingFirst{termReporter: &termReporter{}, bad: "env-a_bad"}
	nodes, err := environment.NewNodeReport(f.reg, rep, stepClock{}, environment.NodeOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(f.aID), Holder: "w", Term: 1}).Run(ctx); err != nil {
		t.Fatalf("the job = %v, want nil", err)
	}
	if len(rep.reports) != 1 || rep.reports[0].Name != "env-a_good" {
		t.Fatalf("reports = %+v, want only env-a_good stored", rep.reports)
	}
}

// failingFirst refuses the node named bad.
type failingFirst struct {
	*termReporter
	bad string
}

func (r *failingFirst) ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, rep agent.Report) (agent.ReportResult, error) {
	if rep.Name == r.bad {
		return agent.ReportResult{}, errors.New("boom")
	}
	return r.termReporter.ReportFromEnvironment(ctx, w, rep)
}

func TestANodeOfAnotherEnvironmentIsLeftOut(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetNodes(agent.Report{Name: "env-b_n1", Status: agent.StatusAlive, Architecture: "x86_64", Version: "k8s"})
	rep := &termReporter{}
	if err := runOnce(t, f, rep, 1); err != nil {
		t.Fatal(err)
	}
	if len(rep.reports) != 0 {
		t.Fatalf("a node that is not named after the environment was reported: %+v", rep.reports)
	}
}

func TestLeaseNamesListTheRegisteredEnvironments(t *testing.T) {
	f := fakeRegistry(t, 4)
	nodes, err := environment.NewNodeReport(f.reg, &termReporter{}, stepClock{}, environment.NodeOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	names, err := nodes.LeaseNames(t.Context())
	if err != nil || len(names) != 2 {
		t.Fatalf("LeaseNames = %v, %v, want two", names, err)
	}
}

type staticSource struct {
	regs []executionenvironment.Registration
}

func (s staticSource) List(context.Context) ([]executionenvironment.Registration, error) {
	return s.regs, nil
}

func TestSyncKeepsAnUnchangedEnvironmentAndDropsARemovedOne(t *testing.T) {
	f := fakeRegistry(t, 4)
	before, _ := f.reg.Lookup(f.aID)
	regs := []executionenvironment.Registration{{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: f.aID, Name: "env-a", Kind: executionenvironment.KindFake}}}
	syncer, err := environment.NewSyncer(staticSource{regs}, f.reg, stepClock{}, environment.SyncOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if after, ok := f.reg.Lookup(f.aID); !ok || after.Env != before.Env {
		t.Fatal("an unchanged environment was built again")
	}
	if _, ok := f.reg.Lookup(f.bID); ok {
		t.Fatal("a removed environment is still registered")
	}
}

func TestSyncLeavesOutAnEnvironmentThatFailsToBuild(t *testing.T) {
	f := fakeRegistry(t, 4)
	id := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	regs := []executionenvironment.Registration{{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{ID: id, Name: "env-c", Kind: executionenvironment.KindKubernetes}}}
	if err := f.reg.Sync(t.Context(), regs); err == nil {
		t.Fatal("a kind with no factory was built")
	}
	if _, ok := f.reg.Lookup(id); ok {
		t.Fatal("an environment that failed to build is registered")
	}
}

// watched is a FakeEnvironment that is a Watcher.
type watched struct {
	*environment.FakeEnvironment
	started chan struct{}
	stopped chan struct{}
}

func (w watched) Routine() routine.Routine {
	return watchRoutine{started: w.started, stopped: w.stopped}
}

type watchRoutine struct{ started, stopped chan struct{} }

func (watchRoutine) Name() string { return "watch" }

func (r watchRoutine) Run(ctx context.Context) error {
	r.started <- struct{}{}
	<-ctx.Done()
	close(r.stopped)
	return nil
}

func TestTheRoutineOfAWatcherRunsWithTheNodeReportAndStopsWithIt(t *testing.T) {
	id := newID()
	w := watched{FakeEnvironment: environment.NewFakeEnvironment("env-w"), started: make(chan struct{}, 1), stopped: make(chan struct{})}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, environment.NewFakeEnvironment("default"), watchFactory{env: w})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(id, "env-w", entity.ResourceGroupID{})}); err != nil {
		t.Fatal(err)
	}
	nodes, err := environment.NewNodeReport(reg, &termReporter{}, stepClock{}, environment.NodeOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(id), Holder: "w", Term: 1}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.started:
	default:
		t.Fatal("the routine of the environment did not run")
	}
	select {
	case <-w.stopped:
	default:
		t.Fatal("the routine of the environment still runs after the job ended")
	}
}

type watchFactory struct{ env environment.Environment }

func (watchFactory) Kind() executionenvironment.Kind { return executionenvironment.KindFake }

func (f watchFactory) Build(context.Context, executionenvironment.Registration) (environment.Environment, error) {
	return f.env, nil
}

// tickClock fires After when the test sends on ticks.
type tickClock struct{ ticks chan time.Time }

func (tickClock) Now() time.Time                         { return time.Unix(0, 0) }
func (c tickClock) After(time.Duration) <-chan time.Time { return c.ticks }

func TestTheJobWaitsForAnEnvironmentToBeSyncedAndKeepsTheWatchRunning(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetSynced(false)
	rep := &termReporter{}
	ticks := make(chan time.Time)
	nodes, err := environment.NewNodeReport(f.reg, rep, tickClock{ticks: ticks}, environment.NodeOptions{Interval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(f.aID), Holder: "w", Term: 1}).Run(ctx)
	}()
	ticks <- time.Now()
	ticks <- time.Now()
	if stored := reportCount(rep); stored != 0 {
		t.Fatalf("reports before the environment is synced = %d, want 0", stored)
	}
	select {
	case err := <-done:
		t.Fatalf("the job ended with %v while the environment was not synced", err)
	default:
	}
	f.a.SetSynced(true)
	ticks <- time.Now()
	ticks <- time.Now()
	if reportCount(rep) == 0 {
		t.Fatal("no node was reported after the environment was synced")
	}
	if err := stopJob(cancel, done); err != nil {
		t.Fatal(err)
	}
}

func reportCount(r *termReporter) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reports)
}

func stopJob(cancel context.CancelFunc, done <-chan error) error {
	func() { defer cancel() }()
	return <-done
}
