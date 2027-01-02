package environment_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

type oneSource struct {
	row executionenvironment.Registration
}

func (s *oneSource) List(context.Context) ([]executionenvironment.Registration, error) {
	return []executionenvironment.Registration{s.row}, nil
}

// failingOnce fails the first write and counts the writes it took.
type failingOnce struct{ calls, written int }

func (r *failingOnce) RecordCapabilities(context.Context, entity.ExecutionEnvironmentID, executionenvironment.Capabilities) error {
	r.calls++
	if r.calls == 1 {
		return errors.New("write failed")
	}
	r.written++
	return nil
}

func TestTheCapabilitiesAreRecordedOnceForABuild(t *testing.T) {
	t.Parallel()
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 1}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	source := &oneSource{row: registration(newID(), "env-a", entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())))}
	source.row.UpdatedAt = time.Unix(100, 0)
	rec := &failingOnce{}
	syncer, err := environment.NewSyncer(source, reg, reconcile.SystemClock{}, environment.SyncOptions{Interval: time.Hour, Capabilities: rec})
	if err != nil {
		t.Fatal(err)
	}
	if err := syncer.Sync(t.Context()); err == nil {
		t.Error("the write that failed was not reported")
	}
	for range 2 {
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if rec.written != 1 {
		t.Errorf("writes = %d, want one", rec.written)
	}
	source.row.UpdatedAt = time.Unix(200, 0)
	if err := syncer.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rec.written != 2 {
		t.Errorf("writes = %d after a new build, want two", rec.written)
	}
}
