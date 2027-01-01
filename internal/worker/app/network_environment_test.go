package app_test

import (
	"context"
	"errors"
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

// networkStore returns the facts it is given and keeps the arguments. A method it does not have
// is not called by these tests.
type networkStore struct {
	networkmachine.Store
	answers network.ActionOutcome
	reqs    []network.Request
	changed []entity.NetworkID

	recorded  network.Answers
	registers bool
	reports   []network.Report
}

func (f *networkStore) Requests(_ context.Context, _ []entity.NetworkID, register bool) ([]network.Request, error) {
	f.registers = register
	return f.reqs, nil
}

func (f *networkStore) RecordAnswers(_ context.Context, a network.Answers) (network.ActionOutcome, error) {
	f.recorded = a
	return f.answers, nil
}

func (f *networkStore) RecordObservations(_ context.Context, r []network.Report, _ time.Time) ([]entity.NetworkID, error) {
	f.reports = r
	return f.changed, nil
}

func networkRows(state network.State, desired network.DesiredState, ids ...entity.NetworkID) []networkmachine.Row {
	out := make([]networkmachine.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, networkmachine.Row{ID: id.Runtime(), State: state, Desired: desired})
	}
	return out
}

func networkAction(t *testing.T, m *networkmachine.Machine, phase string) reconcile.Action[network.State, network.DesiredState] {
	t.Helper()
	for _, a := range m.Actions() {
		if a.Phase() == phase {
			return a
		}
	}
	t.Fatalf("no action %s", phase)
	return nil
}

func resultKinds(rs []reconcile.Result) []reconcile.ResultKind {
	out := make([]reconcile.ResultKind, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Kind)
	}
	return out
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
	var regs []executionenvironment.Registration
	for _, name := range []string{"env-a", "env-b"} {
		regs = append(regs, executionenvironment.Registration{ExecutionEnvironment: executionenvironment.ExecutionEnvironment{
			ID: entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7())), Name: name, Kind: executionenvironment.KindFake,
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
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, true)
	s := &networkStore{reqs: []network.Request{{ID: id}}, changed: []entity.NetworkID{id}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := networkAction(t, m, network.PhaseCreateObject).Apply(context.Background(), networkRows(network.StateCreating, network.NoRequest, id))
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
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, true)
	envs[1].Network.FailNext(errors.New("unreachable"))
	s := &networkStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := networkAction(t, m, network.PhaseCreateObject).Apply(context.Background(), networkRows(network.StateCreating, network.NoRequest, id))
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
	if _, err := networkAction(t, m, network.PhaseCreateObject).Apply(context.Background(), networkRows(network.StateCreating, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.reports) != 1 || s.reports[0].State != network.ObservedCreated {
		t.Fatalf("after the retry recorded %+v, want created", s.reports)
	}
}

func TestWithNoEnvironmentAndNoDefaultACreateWaitsWithAReason(t *testing.T) {
	t.Parallel()
	id := newNetwork()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Sync(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	s := &networkStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, environment.NewNetworkRouter(reg), networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := networkAction(t, m, network.PhaseCreateObject).Apply(context.Background(), networkRows(network.StateCreating, network.NoRequest, id))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || s.recorded.List[0].Err == "" || got[0].Kind != reconcile.Retry {
		t.Fatalf("recorded %+v, result %s, want a wait with its reason", s.recorded.List, got[0].Kind)
	}
}

func TestRepairCreatesTheNetworkWhereAnEnvironmentLacksItAndNeverLeavesReady(t *testing.T) {
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, false)
	s := &networkStore{reqs: []network.Request{{ID: id}}}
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
	got, err := networkAction(t, m, network.PhaseRepairObject).Apply(context.Background(), networkRows(network.StateReady, network.NoRequest, id))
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
	if _, err := networkAction(t, m, network.PhaseRepairObject).Apply(context.Background(), networkRows(network.StateReady, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if envs[0].Network.Creates(name) != 1 || envs[1].Network.Creates(name) != 1 {
		t.Fatal("a network every environment has was created again")
	}
}

func TestRepairOfARejectedCreateIsAFailureRowWithItsCodeAndKeepsReady(t *testing.T) {
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, false)
	envs[1].Network.Reject(id.UUID().String(), "bad", "rejected")
	s := &networkStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Retry: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := networkAction(t, m, network.PhaseRepairObject).Apply(context.Background(), networkRows(network.StateReady, network.NoRequest, id))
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
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, false)
	envs[0].Network.Reject(id.UUID().String(), "bad", "rejected")
	s := &networkStore{reqs: []network.Request{{ID: id}}, answers: network.ActionOutcome{Applied: []entity.NetworkID{id}}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := networkAction(t, m, network.PhaseCreateObject).Apply(context.Background(), networkRows(network.StateCreating, network.NoRequest, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.recorded.List) != 1 || !s.recorded.List[0].Reply.Rejected || s.recorded.List[0].Reply.Code != "bad" {
		t.Fatalf("recorded %+v, want the rejection", s.recorded.List)
	}
}

func TestPurgeIsDoneWhenEveryBuiltEnvironmentReportsAbsent(t *testing.T) {
	t.Parallel()
	id := newNetwork()
	router, envs := newRouter(t, true)
	for _, env := range envs {
		if _, err := env.Network.CreateNetwork(context.Background(), network.Request{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	s := &networkStore{reqs: []network.Request{{ID: id}}, changed: []entity.NetworkID{id}}
	m, err := networkmachine.New(s, router, networkmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := networkAction(t, m, network.PhasePurgeObject).Apply(context.Background(), networkRows(network.StatePurging, network.DesiredPurged, id)); err != nil {
		t.Fatal(err)
	}
	if len(s.reports) != 1 || s.reports[0].State != network.ObservedDeleted {
		t.Fatalf("recorded %+v, want one deleted report", s.reports)
	}
}
