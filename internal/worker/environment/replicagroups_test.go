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

func TestTheReplicaGroupRouterNeedsARegisteredAndSyncedEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewReplicaGroupRouter(f.reg)
	group := entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
	if err := router.Delete(t.Context(), newID(), group); err == nil {
		t.Error("a call to an environment that is not registered succeeded")
	}
	f.a.SetSynced(false)
	if err := router.Delete(t.Context(), f.aID, group); err == nil {
		t.Error("a call to an environment that is not synced succeeded")
	}
	f.a.SetSynced(true)
	if err := router.Delete(t.Context(), f.aID, group); err != nil {
		t.Error(err)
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
