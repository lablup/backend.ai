package replicamachine_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
)

type labelStore struct {
	fakeStore
	targets []deployment.TrafficLabel
	written []deployment.TrafficLabel
	failed  []deployment.TrafficLabelFailure
}

func (s *labelStore) LabelTargets(context.Context, deployment.ReplicaState, []deployment.ReplicaID) ([]deployment.TrafficLabel, error) {
	return s.targets, nil
}

func (s *labelStore) RecordLabels(_ context.Context, _ deployment.ReplicaState, written []deployment.TrafficLabel, failed []deployment.TrafficLabelFailure) ([]deployment.ReplicaID, error) {
	s.written, s.failed = written, failed
	var ids []deployment.ReplicaID
	for _, l := range written {
		ids = append(ids, l.ID)
	}
	for _, f := range failed {
		ids = append(ids, f.ID)
	}
	return ids, nil
}

// fakeLabels fails the write of the kernel "down".
type fakeLabels struct{}

func (fakeLabels) LabelReplica(_ context.Context, _ *entity.ExecutionEnvironmentID, r appaddress.Replica) (appaddress.Reply, error) {
	if r.Kernel == "down" {
		return appaddress.Reply{}, errors.New("unreachable")
	}
	return appaddress.Reply{}, nil
}

func TestTheResultOfALabelFollowsItsWrite(t *testing.T) {
	up, down, unplaced, gone := newID(), newID(), newID(), newID()
	s := &labelStore{targets: []deployment.TrafficLabel{
		{ID: up, Kernel: "up"}, {ID: down, Kernel: "down"}, {ID: unplaced, Receiving: true},
	}}
	m, err := replicamachine.New(s, nil, fakeLabels{})
	if err != nil {
		t.Fatal(err)
	}
	label := m.Actions()[1]
	if label.Phase() != deployment.PhaseLabelTraffic || label.State() != deployment.ReplicaTerminating {
		t.Fatalf("action = %s in %s", label.Phase(), label.State())
	}
	got, err := label.Apply(t.Context(), rows(deployment.ReplicaTerminating, up, down, unplaced, gone))
	if err != nil {
		t.Fatal(err)
	}
	want := []reconcile.ResultKind{reconcile.Applied, reconcile.Retry, reconcile.Done, reconcile.Stale}
	if !slices.Equal(kinds(got), want) {
		t.Fatalf("results = %v, want %v", kinds(got), want)
	}
	if len(s.written) != 1 || len(s.failed) != 1 || s.failed[0].ID != down {
		t.Fatalf("written = %v, failed = %v", s.written, s.failed)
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
