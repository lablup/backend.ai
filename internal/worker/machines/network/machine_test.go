package networkmachine_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
)

func newNetwork() entity.NetworkID { return entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7())) }

// fakeStore returns the facts it is given and keeps the arguments.
type fakeStore struct {
	outcome network.Outcome
	answers network.ActionOutcome
	reqs    []network.Request
	changed []entity.NetworkID
	err     error

	timeout   time.Duration
	recorded  network.Answers
	registers bool
	reports   []network.Report
}

func (f *fakeStore) Current(context.Context, []entity.NetworkID) ([]networkmachine.Row, error) {
	return nil, f.err
}

func (f *fakeStore) Candidates(context.Context, network.Transition, network.Scan) ([]entity.NetworkID, error) {
	return nil, f.err
}

func (f *fakeStore) Apply(_ context.Context, _ network.Transition, _ []entity.NetworkID, timeout time.Duration) (network.Outcome, error) {
	f.timeout = timeout
	return f.outcome, f.err
}

func (f *fakeStore) Purge(context.Context, []entity.NetworkID) (network.Outcome, error) {
	return f.outcome, f.err
}

func (f *fakeStore) ActionCandidates(context.Context, network.ActionScan) ([]entity.NetworkID, error) {
	return nil, f.err
}

func (f *fakeStore) Requests(_ context.Context, _ []entity.NetworkID, register bool) ([]network.Request, error) {
	f.registers = register
	return f.reqs, f.err
}

func (f *fakeStore) RecordAnswers(_ context.Context, a network.Answers) (network.ActionOutcome, error) {
	f.recorded = a
	return f.answers, f.err
}

func (f *fakeStore) RecordObservations(_ context.Context, r []network.Report, _ time.Time) ([]entity.NetworkID, error) {
	f.reports = r
	return f.changed, f.err
}

type fakeRuntime struct {
	notLoaded bool
	reply     network.Reply
	err       error
	reports   []network.Report

	created []network.Request
	purged  []network.Target
	asked   []network.Target
}

func (r *fakeRuntime) Loaded() bool { return !r.notLoaded }

func (r *fakeRuntime) CreateNetwork(_ context.Context, req network.Request) (network.Reply, error) {
	r.created = append(r.created, req)
	return r.reply, r.err
}

func (r *fakeRuntime) PurgeNetwork(_ context.Context, t network.Target) error {
	r.purged = append(r.purged, t)
	return r.err
}

func (r *fakeRuntime) RepairNetwork(context.Context, network.Request) (network.Reply, error) {
	return r.reply, r.err
}

func (r *fakeRuntime) Observe(_ context.Context, targets []network.Target) ([]network.Report, error) {
	r.asked = append(r.asked, targets...)
	return r.reports, nil
}

func rows(state network.State, desired network.DesiredState, ids ...entity.NetworkID) []networkmachine.Row {
	out := make([]networkmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, networkmachine.Row{ID: id.Runtime(), State: state, Desired: desired})
	}
	return out
}

func kinds(rs []reconcile.Result) []reconcile.ResultKind {
	out := make([]reconcile.ResultKind, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
}

func stepOf(t *testing.T, m *networkmachine.Machine, phase string, from network.State) reconcile.Step[network.State, network.DesiredState] {
	t.Helper()
	for _, s := range m.Steps() {
		if tr := s.Transition(); tr.Phase == phase && tr.From == from {
			return s
		}
	}
	t.Fatalf("no step %s from %s", phase, from)
	return nil
}

func TestMachineHasAStepForEachTransitionAndNoActionsWithoutARuntime(t *testing.T) {
	m, err := networkmachine.New(&fakeStore{}, nil, networkmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var got, want []string
	for _, s := range m.Steps() {
		got = append(got, s.Transition().Phase+"/"+string(s.Transition().From))
	}
	for _, tr := range network.Transitions() {
		want = append(want, tr.Phase+"/"+string(tr.From))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("steps = %v, want %v", got, want)
	}
	if len(m.Actions()) != 0 {
		t.Fatalf("actions = %d, want 0 without a runtime", len(m.Actions()))
	}
	if _, err := networkmachine.New(nil, nil, networkmachine.Options{}); err == nil {
		t.Fatal("New(nil) = nil error")
	}
}

func TestBeginPurgeIsWaitForANetworkThatASessionNames(t *testing.T) {
	free, named, gone := newNetwork(), newNetwork(), newNetwork()
	m, err := networkmachine.New(&fakeStore{outcome: network.Outcome{Moved: []entity.NetworkID{free}, Waiting: []entity.NetworkID{named}}}, nil, networkmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := stepOf(t, m, network.PhaseBeginPurge, network.StateReady).Apply(context.Background(),
		rows(network.StateReady, network.DesiredPurged, free, named, gone))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := []reconcile.ResultKind{reconcile.Done, reconcile.Wait, reconcile.Stale}; !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
}

func TestCreateActionRegistersAndMapsTheAnswers(t *testing.T) {
	ok, retry, rejected := newNetwork(), newNetwork(), newNetwork()
	s := &fakeStore{
		reqs:    []network.Request{{ID: ok}, {ID: retry}, {ID: rejected}},
		answers: network.ActionOutcome{Retry: []entity.NetworkID{retry}, Applied: []entity.NetworkID{rejected}},
	}
	m, err := networkmachine.New(s, &fakeRuntime{}, networkmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var create reconcile.Action[network.State, network.DesiredState]
	for _, a := range m.Actions() {
		if a.Phase() == network.PhaseCreateObject {
			create = a
		}
	}
	got, err := create.Apply(context.Background(), rows(network.StateCreating, network.NoRequest, ok, retry, rejected, newNetwork()))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := []reconcile.ResultKind{reconcile.Done, reconcile.Retry, reconcile.Applied, reconcile.Stale}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if !s.registers {
		t.Fatal("create did not register the runtime objects")
	}
}

func TestDeleteActionRecordsAnAbsentNetworkAsDeleted(t *testing.T) {
	id := newNetwork()
	s := &fakeStore{reqs: []network.Request{{ID: id}}, changed: []entity.NetworkID{id}}
	m, err := networkmachine.New(s, &fakeRuntime{reports: []network.Report{{Name: id.UUID().String(), State: network.ObservedAbsent}}}, networkmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, a := range m.Actions() {
		if a.Phase() != network.PhasePurgeObject {
			continue
		}
		got, err := a.Apply(context.Background(), rows(network.StatePurging, network.DesiredPurged, id))
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if len(s.reports) != 1 || s.reports[0].State != network.ObservedDeleted {
			t.Fatalf("recorded %+v, want one deleted report", s.reports)
		}
		if got[0].Kind != reconcile.Applied {
			t.Fatalf("result = %s, want applied", got[0].Kind)
		}
		if s.registers {
			t.Fatal("delete registered a runtime object")
		}
	}
}

func TestAFailedCallIsRecordedAsAnError(t *testing.T) {
	id := newNetwork()
	s := &fakeStore{reqs: []network.Request{{ID: id}}}
	m, err := networkmachine.New(s, &fakeRuntime{err: errors.New("unreachable")}, networkmachine.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := m.Actions()[0].Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(s.recorded.List) != 1 || s.recorded.List[0].Err != "unreachable" {
		t.Fatalf("recorded %+v, want one answer with the error", s.recorded.List)
	}
}

func actionOf(t *testing.T, m *networkmachine.Machine, phase string) reconcile.Action[network.State, network.DesiredState] {
	t.Helper()
	for _, a := range m.Actions() {
		if a.Phase() == phase {
			return a
		}
	}
	t.Fatalf("no action %s", phase)
	return nil
}

// newRouter returns the network router on a registry of two fake environments and the default.
func newRouter(t *testing.T, withDefault bool) (*environment.NetworkRouter, []*environment.FakeEnvironment) {
	t.Helper()
	var def environment.Environment
	var defaultEnv *environment.FakeEnvironment
	if withDefault {
		defaultEnv = environment.NewFakeEnvironment("default")
		def = defaultEnv
	}
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 4}, def, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	group := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	var regs []executionenvironment.Registration
	for _, name := range []string{"env-a", "env-b"} {
		regs = append(regs, executionenvironment.Registration{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{
			ID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())), Name: name, Kind: executionenvironment.KindFake, ResourceGroupID: group,
		}})
	}
	if err := reg.Sync(t.Context(), regs); err != nil {
		t.Fatal(err)
	}
	var envs []*environment.FakeEnvironment
	for _, r := range regs {
		found, _ := reg.Lookup(r.ID)
		envs = append(envs, found.Env.(*environment.FakeEnvironment))
	}
	if defaultEnv != nil {
		envs = append(envs, defaultEnv)
	}
	return environment.NewNetworkRouter(reg), envs
}

func TestCreateFansOutToEveryEnvironmentAndTheDefaultAndRecordsTheSumAsCreated(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, true)
	s := &fakeStore{reqs: []network.Request{{ID: id}}, changed: []entity.NetworkID{id}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	for i, env := range envs {
		if env.Network.Creates(id.UUID().String()) != 1 {
			t.Errorf("environment %d did not get the create", i)
		}
	}
	if len(s.reports) != 1 || s.reports[0].State != network.ObservedCreated {
		t.Fatalf("recorded %+v, want one created report", s.reports)
	}
	if got[0].Kind != reconcile.Applied {
		t.Fatalf("result = %s, want applied", got[0].Kind)
	}
}

func TestACreateThatFailsInOneEnvironmentIsRecordedAsAnErrorAndNotReady(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, true)
	envs[1].Network.FailNext(errors.New("unreachable"))
	s := &fakeStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || !strings.Contains(s.recorded.List[0].Err, "env-b") {
		t.Fatalf("recorded %+v, want an error that names the environment", s.recorded.List)
	}
	for _, r := range s.reports {
		if r.State == network.ObservedCreated {
			t.Fatalf("recorded %+v: the network is not created in every environment", s.reports)
		}
	}
	if got[0].Kind != reconcile.Retry {
		t.Fatalf("result = %s, want retry", got[0].Kind)
	}
	if _, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.reports) != 1 || s.reports[0].State != network.ObservedCreated {
		t.Fatalf("after the retry recorded %+v, want created", s.reports)
	}
}

func TestAnActionWaitsBeforeTheRegistryIsLoaded(t *testing.T) {
	id := newNetwork()
	s := &fakeStore{reqs: []network.Request{{ID: id}}}
	m, err := networkmachine.New(s, &fakeRuntime{notLoaded: true}, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{network.PhaseCreateObject, network.PhasePurgeObject, network.PhaseRepairObject} {
		got, err := actionOf(t, m, phase).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id))
		if err != nil {
			t.Fatal(err)
		}
		if got[0].Kind != reconcile.Wait || len(s.recorded.List) != 0 {
			t.Fatalf("%s: result %s, recorded %+v, want wait and no failure row", phase, got[0].Kind, s.recorded.List)
		}
	}
}

func TestWithNoEnvironmentAndNoDefaultACreateWaitsWithAReason(t *testing.T) {
	id := newNetwork()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	s := &fakeStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, environment.NewNetworkRouter(reg), networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || s.recorded.List[0].Err == "" || got[0].Kind != reconcile.Retry {
		t.Fatalf("recorded %+v, result %s, want a wait with its reason", s.recorded.List, got[0].Kind)
	}
}

func TestRepairCreatesTheNetworkWhereAnEnvironmentLacksItAndNeverLeavesReady(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, false)
	s := &fakeStore{reqs: []network.Request{{ID: id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	name := id.UUID().String()
	for _, env := range envs[:1] {
		if _, err := env.Network.CreateNetwork(context.Background(), network.Request{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := actionOf(t, m, network.PhaseRepairObject).Apply(context.Background(), rows(network.StateReady, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if envs[1].Network.Creates(name) != 1 {
		t.Fatal("the environment that lacked the network was not asked to create it")
	}
	if len(s.reports) != 0 || len(s.recorded.List) != 1 || s.recorded.List[0].Err != "" || s.recorded.List[0].Reply.Rejected {
		t.Fatalf("repair recorded reports %+v and answers %+v, want nothing that moves the network", s.reports, s.recorded.List)
	}
	if got[0].Kind != reconcile.Done {
		t.Fatalf("result = %s, want done", got[0].Kind)
	}
	if s.registers {
		t.Fatal("repair registered a runtime object")
	}
	// A network every environment has needs no create.
	if _, err := actionOf(t, m, network.PhaseRepairObject).Apply(context.Background(), rows(network.StateReady, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if envs[0].Network.Creates(name) != 1 || envs[1].Network.Creates(name) != 1 {
		t.Fatal("a network every environment has was created again")
	}
}

func TestRepairOfARejectedCreateIsAFailureRowWithItsCodeAndKeepsReady(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, false)
	envs[1].Network.Reject(id.UUID().String(), "bad", "rejected")
	s := &fakeStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := actionOf(t, m, network.PhaseRepairObject).Apply(context.Background(), rows(network.StateReady, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || s.recorded.List[0].Reply.Rejected || s.recorded.List[0].Err == "" || s.recorded.List[0].Code != "bad" || len(s.reports) != 0 {
		t.Fatalf("recorded %+v and %+v, want one failure with the code and no report", s.recorded.List, s.reports)
	}
	if got[0].Kind != reconcile.Retry {
		t.Fatalf("result = %s, want retry (the failure backoff spaces it out)", got[0].Kind)
	}
}

func TestACreateRejectedByAnEnvironmentFailsTheNetwork(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, false)
	envs[0].Network.Reject(id.UUID().String(), "bad", "rejected")
	s := &fakeStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Applied: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || !s.recorded.List[0].Reply.Rejected || s.recorded.List[0].Reply.Code != "bad" {
		t.Fatalf("recorded %+v, want the rejection", s.recorded.List)
	}
}

func TestTheCreateTimeoutReachesTheStoreAndDefaultsToTenMinutes(t *testing.T) {
	for _, c := range []struct{ set, want time.Duration }{{0, networkmachine.DefaultCreateTimeout}, {time.Minute, time.Minute}} {
		s := &fakeStore{outcome: network.Outcome{}}
		m, err := networkmachine.New(s, nil, networkmachine.Options{CreateTimeout: c.set})
		if err != nil {
			t.Fatal(err)
		}
		id := newNetwork()
		step := stepOf(t, m, network.PhaseTimeout, network.StateCreating)
		if _, err := step.Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id)); err != nil {
			t.Fatal(err)
		}
		if s.timeout != c.want {
			t.Fatalf("timeout = %s, want %s", s.timeout, c.want)
		}
	}
	if _, err := networkmachine.New(&fakeStore{}, nil, networkmachine.Options{CreateTimeout: -1}); err == nil {
		t.Fatal("a negative create timeout was accepted")
	}
}

func TestPurgeIsDoneWhenEveryBuiltEnvironmentReportsAbsent(t *testing.T) {
	id := newNetwork()
	router, envs := newRouter(t, true)
	for _, env := range envs {
		if _, err := env.Network.CreateNetwork(context.Background(), network.Request{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	s := &fakeStore{reqs: []network.Request{{ID: id}}, changed: []entity.NetworkID{id}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := actionOf(t, m, network.PhasePurgeObject).Apply(context.Background(), rows(network.StatePurging, network.DesiredPurged, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.reports) != 1 || s.reports[0].State != network.ObservedDeleted {
		t.Fatalf("recorded %+v, want one deleted report", s.reports)
	}
}

func TestAFailedCreateRecordsNoCreatedReport(t *testing.T) {
	id := newNetwork()
	rt := &fakeRuntime{err: errors.New("one environment is down"), reports: []network.Report{{Name: id.UUID().String(), State: network.ObservedCreated}}}
	s := &fakeStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, rt, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := actionOf(t, m, network.PhaseCreateObject).Apply(context.Background(), rows(network.StateCreating, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.reports) != 0 || len(rt.asked) != 0 || got[0].Kind != reconcile.Retry {
		t.Fatalf("recorded %+v after asking %v, result %s, want no report and a retry", s.reports, rt.asked, got[0].Kind)
	}
}
