package replicamachine_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

type healthStore struct {
	fakeStore
	targets  map[deployment.ReplicaID]session.KernelTarget
	recorded map[deployment.ReplicaID]session.KernelHealthReport
}

func (s *healthStore) HealthTargets(context.Context, []deployment.ReplicaID) (map[deployment.ReplicaID]session.KernelTarget, error) {
	return s.targets, nil
}

func (s *healthStore) RecordHealth(_ context.Context, _ []deployment.ReplicaID, reports map[deployment.ReplicaID]session.KernelHealthReport) error {
	s.recorded = maps.Clone(reports)
	return nil
}

type fakeHealth struct {
	reports []session.KernelHealthReport
	err     error
}

func (f fakeHealth) ObserveHealth(context.Context, []session.KernelTarget) ([]session.KernelHealthReport, error) {
	return f.reports, f.err
}

func TestOnlyTheReportedReplicasAreRecorded(t *testing.T) {
	a, b := newID(), newID()
	s := &healthStore{targets: map[deployment.ReplicaID]session.KernelTarget{a: {Name: "a"}, b: {Name: "b"}}}
	m, err := replicamachine.New(s, fakeHealth{reports: []session.KernelHealthReport{{Name: "a", Health: session.KernelHealthy}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	observe := m.Actions()[1]
	if observe.Phase() != deployment.PhaseObserveHealth || observe.State() != deployment.ReplicaRunning {
		t.Fatalf("action = %s in %s", observe.Phase(), observe.State())
	}
	got, err := observe.Apply(t.Context(), rows(deployment.ReplicaRunning, a, b))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Kind != reconcile.Done || got[1].Kind != reconcile.Done {
		t.Fatalf("results = %v, want two Done", got)
	}
	if len(s.recorded) != 1 || s.recorded[a].Health != session.KernelHealthy {
		t.Fatalf("recorded = %v, want the report of a only", s.recorded)
	}
}

func TestAFailedReadOfTheHealthRecordsNothing(t *testing.T) {
	a := newID()
	s := &healthStore{targets: map[deployment.ReplicaID]session.KernelTarget{a: {Name: "a"}}}
	m, err := replicamachine.New(s, fakeHealth{err: errors.New("unreachable")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Actions()[1].Apply(t.Context(), rows(deployment.ReplicaRunning, a)); err == nil || s.recorded != nil {
		t.Fatalf("Apply = %v, recorded %v, want an error and nothing recorded", err, s.recorded)
	}
}
