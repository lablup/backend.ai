package replicamachine_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

type labelStore struct {
	fakeStore
	targets  map[deployment.ReplicaID]deployment.TrafficLabel
	recorded map[deployment.ReplicaID]string
}

func (s *labelStore) BeginLabel(_ context.Context, _ deployment.ReplicaState, id deployment.ReplicaID) (deployment.TrafficLabel, bool, error) {
	t, ok := s.targets[id]
	return t, ok, nil
}

func (s *labelStore) RecordLabel(_ context.Context, _ deployment.ReplicaState, label deployment.TrafficLabel, failed string) (bool, error) {
	s.recorded[label.ID] = failed
	return true, nil
}

// fakeLabels refuses the kernel "refused" and does not answer for the kernels of the
// environment down until the call ends.
type fakeLabels struct {
	down  entity.ExecutionEnvironmentID
	calls map[string]int
}

func (f fakeLabels) LabelReplica(ctx context.Context, env *entity.ExecutionEnvironmentID, r appaddress.Replica) (appaddress.Reply, error) {
	f.calls[r.Kernel]++
	switch {
	case env != nil && *env == f.down:
		<-ctx.Done()
		return appaddress.Reply{}, ctx.Err()
	case r.Kernel == "refused":
		return appaddress.Reply{Rejected: true, Code: "invalid", Message: "no"}, nil
	}
	return appaddress.Reply{}, nil
}

func TestTheResultOfALabelFollowsItsWrite(t *testing.T) {
	up, refused, unplaced, gone := newID(), newID(), newID(), newID()
	s := &labelStore{recorded: map[deployment.ReplicaID]string{}, targets: map[deployment.ReplicaID]deployment.TrafficLabel{
		up: {ID: up, Kernel: "up", Timeout: time.Minute}, refused: {ID: refused, Kernel: "refused", Timeout: time.Minute},
		unplaced: {ID: unplaced, Receiving: true},
	}}
	m, err := replicamachine.New(s, nil, fakeLabels{calls: map[string]int{}})
	if err != nil {
		t.Fatal(err)
	}
	label := m.Actions()[1]
	if label.Phase() != deployment.PhaseLabelTraffic || label.State() != deployment.ReplicaTerminating {
		t.Fatalf("action = %s in %s", label.Phase(), label.State())
	}
	got, err := label.Apply(t.Context(), rows(deployment.ReplicaTerminating, up, refused, unplaced, gone))
	if err != nil {
		t.Fatal(err)
	}
	want := []reconcile.ResultKind{reconcile.Applied, reconcile.Retry, reconcile.Wait, reconcile.Stale}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if len(s.recorded) != 2 || s.recorded[up] != "" || s.recorded[refused] == "" {
		t.Fatalf("recorded = %v", s.recorded)
	}
}

func TestAnEnvironmentThatDoesNotAnswerDelaysTheOthersOnce(t *testing.T) {
	first, second, up := newID(), newID(), newID()
	down := entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
	s := &labelStore{recorded: map[deployment.ReplicaID]string{}, targets: map[deployment.ReplicaID]deployment.TrafficLabel{
		first:  {ID: first, Kernel: "a", EnvironmentID: &down, Timeout: time.Millisecond},
		second: {ID: second, Kernel: "b", EnvironmentID: &down, Timeout: time.Millisecond},
		up:     {ID: up, Kernel: "up", Timeout: time.Minute},
	}}
	labels := fakeLabels{down: down, calls: map[string]int{}}
	m, err := replicamachine.New(s, nil, labels)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Actions()[1].Apply(t.Context(), rows(deployment.ReplicaTerminating, first, second, up))
	if err != nil {
		t.Fatal(err)
	}
	want := []reconcile.ResultKind{reconcile.Retry, reconcile.Retry, reconcile.Applied}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if labels.calls["a"] != 1 || labels.calls["b"] != 0 || s.recorded[up] != "" || s.recorded[second] == "" {
		t.Fatalf("calls = %v, recorded = %v", labels.calls, s.recorded)
	}
}

func TestAWorkerWithNoEnvironmentLabelsNoRunningReplica(t *testing.T) {
	m, err := replicamachine.New(&fakeStore{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range m.Actions() {
		if a.Phase() == deployment.PhaseLabelTraffic && a.State() != deployment.ReplicaTerminating {
			t.Fatalf("an action labels %s replicas", a.State())
		}
	}
}
