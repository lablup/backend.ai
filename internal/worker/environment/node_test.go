package environment_test

import (
	"context"
	"errors"
	"log/slog"
	"maps"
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

// nodeOptions has a label timeout apart from the interval, which a test clock tells them by.
func nodeOptions() environment.NodeOptions {
	return environment.NodeOptions{Interval: time.Second, LabelTimeout: 500 * time.Millisecond}
}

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
	nodes, err := environment.NewNodeReport(f.reg, rep, stepClock{}, nodeOptions())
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
	if len(rep.writes) != 1 || rep.writes[0].Environment != f.aID || rep.writes[0].Lease.Term != 3 || *rep.writes[0].ResourceGroup != f.groupID {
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
	nodes, err := environment.NewNodeReport(f.reg, rep, stepClock{}, nodeOptions())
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

// resultReporter answers every node with the result of its name.
type resultReporter map[string]agent.ReportResult

func (r resultReporter) ReportFromEnvironment(_ context.Context, _ agent.EnvironmentWrite, rep agent.Report) (agent.ReportResult, error) {
	return r[rep.Name], nil
}

func applied() agent.ReportResult {
	return agent.ReportResult{
		Applied: true, AgentID: entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())), ResourceGroupID: newGroupID(), Schedulable: true,
	}
}

func newGroupID() entity.ResourceGroupID {
	return entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
}

func nodeReports(names ...string) []agent.Report {
	out := make([]agent.Report, len(names))
	for i, name := range names {
		out[i] = agent.Report{Name: name, Status: agent.StatusAlive, Architecture: "x86_64", Version: "k8s"}
	}
	return out
}

func TestTheNodeOfAnAppliedReportIsLabelledWithTheIDsOfTheResult(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetNodes(nodeReports("env-a_n1", "env-a_closed", "env-a_old")...)
	closed := applied()
	closed.Schedulable = false
	res := resultReporter{
		"env-a_n1": applied(), "env-a_closed": closed, "env-a_old": {AgentID: applied().AgentID, ResourceGroupID: newGroupID()},
	}
	nodes, err := environment.NewNodeReport(f.reg, res, stepClock{}, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(f.aID), Holder: "w", Term: 1}).Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[entity.AgentID]agent.NodeLabels{}
	for _, name := range []string{"env-a_n1", "env-a_closed"} {
		r := res[name]
		want[r.AgentID] = agent.NodeLabels{AgentID: r.AgentID, ResourceGroupID: r.ResourceGroupID, Schedulable: r.Schedulable}
	}
	if got := f.a.NodeLabels(); !maps.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
}

// warnings counts the records of the label of a node.
type warnings struct {
	slog.Handler
	mu    sync.Mutex
	nodes []string
}

func (w *warnings) Enabled(context.Context, slog.Level) bool { return true }

func (w *warnings) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "label the node failed" {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "node" {
			w.nodes = append(w.nodes, a.Value.String())
		}
		return true
	})
	return nil
}

func (w *warnings) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.nodes)
}

func TestAFailedLabelIsLoggedOnceForAReasonAndDoesNotStopTheReport(t *testing.T) {
	logged := &warnings{Handler: slog.DiscardHandler}
	before := slog.Default()
	slog.SetDefault(slog.New(logged))
	t.Cleanup(func() { slog.SetDefault(before) })

	f := fakeRegistry(t, 4)
	f.a.SetNodes(nodeReports("env-a_n1", "env-a_n2")...)
	f.a.FailLabelNode(errors.New("forbidden"))
	rep := &termReporter{}
	ticks := make(chan time.Time)
	nodes, err := environment.NewNodeReport(f.reg, appliedReporter{rep}, tickClock{ticks: ticks}, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() {
		done <- nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(f.aID), Holder: "w", Term: 1}).Run(ctx)
	}()
	// A tick is taken once the pass before it has ended.
	pass := func(want int, why string) {
		t.Helper()
		ticks <- time.Now()
		ticks <- time.Now()
		if got := logged.count(); got != want {
			t.Fatalf("%s: warnings = %d, want %d", why, got, want)
		}
	}
	pass(2, "the same reason in several passes")
	if stored := reportCount(rep); stored < 4 {
		t.Fatalf("reports = %d, want both nodes in every pass", stored)
	}
	f.a.FailLabelNode(errors.New("timeout"))
	pass(4, "another reason")
	f.a.FailLabelNode(nil)
	pass(4, "success")
	f.a.FailLabelNode(errors.New("timeout"))
	pass(6, "a failure after a success")
	f.a.SetNodes()
	pass(6, "the nodes are gone")
	f.a.SetNodes(nodeReports("env-a_n1", "env-a_n2")...)
	pass(8, "the nodes are back")
}

// appliedReporter answers an applied result for the reports termReporter accepts.
type appliedReporter struct{ *termReporter }

func (r appliedReporter) ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, rep agent.Report) (agent.ReportResult, error) {
	if _, err := r.termReporter.ReportFromEnvironment(ctx, w, rep); err != nil {
		return agent.ReportResult{}, err
	}
	return applied(), nil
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
	nodes, err := environment.NewNodeReport(f.reg, &termReporter{}, stepClock{}, nodeOptions())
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
	regs := []executionenvironment.Registration{registration(f.aID, "env-a", f.groupID)}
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
	nodes, err := environment.NewNodeReport(reg, &termReporter{}, stepClock{}, nodeOptions())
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

// tickClock fires After of the interval when the test sends on ticks. A label never times out.
type tickClock struct{ ticks chan time.Time }

func (tickClock) Now() time.Time { return time.Unix(0, 0) }

func (c tickClock) After(d time.Duration) <-chan time.Time {
	if d != time.Second {
		return nil
	}
	return c.ticks
}

func TestTheJobWaitsForAnEnvironmentToBeSyncedAndKeepsTheWatchRunning(t *testing.T) {
	f := fakeRegistry(t, 4)
	f.a.SetSynced(false)
	rep := &termReporter{}
	ticks := make(chan time.Time)
	nodes, err := environment.NewNodeReport(f.reg, rep, tickClock{ticks: ticks}, nodeOptions())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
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
}

func reportCount(r *termReporter) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reports)
}

// changing is a watched environment whose routine tells one change and a resync.
type changing struct {
	watched
	target  entity.RuntimeID
	changed *func(entity.RuntimeID)
	synced  *func()
}

func (c changing) Notify(changed func(entity.RuntimeID), resynced func()) {
	*c.changed, *c.synced = changed, resynced
}

func (c changing) Routine() routine.Routine { return changingRoutine{c} }

type changingRoutine struct{ c changing }

func (changingRoutine) Name() string { return "changing watch" }

func (r changingRoutine) Run(ctx context.Context) error {
	(*r.c.synced)()
	(*r.c.changed)(r.c.target)
	<-ctx.Done()
	return nil
}

type sink struct {
	changes  chan executionenvironment.Change
	resynced chan entity.ExecutionEnvironmentID
}

func (s sink) Changed(c executionenvironment.Change)      { s.changes <- c }
func (s sink) Resynced(env entity.ExecutionEnvironmentID) { s.resynced <- env }

func TestTheChangesOfAWatcherReachTheSinkWithItsEnvironment(t *testing.T) {
	id := newID()
	target := entity.RuntimeID{Type: entity.KernelKind{}.FieldType(), UUID: uuid.Must(uuid.NewV7())}
	env := changing{
		watched: watched{FakeEnvironment: environment.NewFakeEnvironment("env-c")}, target: target,
		changed: new(func(entity.RuntimeID)), synced: new(func()),
	}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, nil, watchFactory{env: env})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{registration(id, "env-c", entity.ResourceGroupID{})}); err != nil {
		t.Fatal(err)
	}
	s := sink{changes: make(chan executionenvironment.Change, 1), resynced: make(chan entity.ExecutionEnvironmentID, 1)}
	opts := nodeOptions()
	opts.Changes = s
	nodes, err := environment.NewNodeReport(reg, &termReporter{}, stepClock{}, opts)
	if err != nil {
		t.Fatal(err)
	}
	g, ctx := routine.NewGroup(t.Context())
	g.Go(nodes.Job(worker.Lease{Name: executionenvironment.LeaseName(id), Holder: "w", Term: 1}))
	defer func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			t.Error(err)
		}
	}()
	select {
	case got := <-s.resynced:
		if got != id {
			t.Errorf("resynced %v, want %v", got, id)
		}
	case <-ctx.Done():
		t.Fatal("no resync reached the sink")
	}
	select {
	case got := <-s.changes:
		if want := (executionenvironment.Change{Environment: id, Target: target}); got != want {
			t.Errorf("changed %v, want %v", got, want)
		}
	case <-ctx.Done():
		t.Fatal("no change reached the sink")
	}
}
