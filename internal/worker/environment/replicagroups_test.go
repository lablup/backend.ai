package environment_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/reconcile"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

func TestTheReplicaGroupRouterNeedsASyncedEnvironmentToObserveOnly(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewReplicaGroupRouter(f.reg)
	group := entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
	ids := []replicagroup.ReplicaGroupID{group}
	if err := router.Delete(t.Context(), newID(), group); err == nil {
		t.Error("a call to an environment that is not registered succeeded")
	}
	// The default replica groups of the fake environment answer every call.
	f.a.SetSynced(false)
	spec := replicagroup.ReplicaGroupSpec{Group: group}
	if reply, err := router.Apply(t.Context(), f.aID, spec); err != nil || !reply.Rejected {
		t.Errorf("apply = %+v, %v, want the answer of the environment", reply, err)
	}
	scale := replicagroup.Scale{Fixed: &replicagroup.FixedScale{Replicas: 1}}
	if reply, err := router.Scale(t.Context(), f.aID, group, scale); err != nil || !reply.Rejected {
		t.Errorf("scale = %+v, %v, want the answer of the environment", reply, err)
	}
	if reports, err := router.Observe(t.Context(), f.aID, ids); err == nil || len(reports) != 0 {
		t.Errorf("observe = %+v, %v, want an error and no report", reports, err)
	}
	if err := router.Delete(t.Context(), f.aID, group); err != nil {
		t.Errorf("delete: %v", err)
	}
	f.a.SetSynced(true)
	if reports, err := router.Observe(t.Context(), f.aID, ids); err != nil || len(reports) != 1 || !reports[0].Absent {
		t.Errorf("observe = %+v, %v, want the group absent", reports, err)
	}
}

// firstReadSource fails its first read and then lists nothing.
type firstReadSource struct{ reads int }

func (s *firstReadSource) List(context.Context) ([]executionenvironment.Registration, error) {
	s.reads++
	if s.reads == 1 {
		return nil, errors.New("the database failed")
	}
	return nil, nil
}

func TestTheFirstReadOfTheEnvironmentsIsToldOnce(t *testing.T) {
	t.Parallel()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	syncer, err := environment.NewSyncer(&firstReadSource{}, reg, reconcile.SystemClock{},
		environment.SyncOptions{Interval: time.Hour, FirstRead: func() { told++ }})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 1, 1} {
		if err := syncer.Sync(t.Context()); (err != nil) != (i == 0) {
			t.Fatalf("sync %d: %v", i, err)
		}
		if told != want {
			t.Errorf("sync %d: told %d times, want %d", i, told, want)
		}
	}
}
