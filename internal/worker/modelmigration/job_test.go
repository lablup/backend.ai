package modelmigrationjob

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

type fakeStore struct {
	ids   []entity.DeploymentID
	fails entity.DeploymentID
	tried []entity.DeploymentID
}

func (f *fakeStore) Unmigrated(_ context.Context, after entity.DeploymentID, limit int) ([]entity.DeploymentID, error) {
	var out []entity.DeploymentID
	for _, id := range f.ids {
		if id.UUID().String() > after.UUID().String() && len(out) < limit {
			out = append(out, id)
		}
	}
	return out, nil
}

func (f *fakeStore) Migrate(_ context.Context, id entity.DeploymentID) (bool, error) {
	f.tried = append(f.tried, id)
	if id == f.fails {
		return false, errors.New("write failed")
	}
	return true, nil
}

type fakeClock struct{}

func (fakeClock) Now() time.Time                       { return time.Unix(0, 0) }
func (fakeClock) After(time.Duration) <-chan time.Time { return nil }

func TestOnceTriesEveryDeploymentPastOneThatFails(t *testing.T) {
	f := &fakeStore{}
	for n := range byte(5) {
		f.ids = append(f.ids, entity.NewID[entity.DeploymentKind](uuid.UUID{15: n + 1}))
	}
	f.fails = f.ids[1]
	j, err := New(f, Options{Batch: 2}, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Once(t.Context()); err == nil {
		t.Fatal("the failure is not reported")
	}
	if !slices.Equal(f.tried, f.ids) {
		t.Fatalf("tried = %v", f.tried)
	}
}

func TestOptionsComplete(t *testing.T) {
	got, err := Options{}.Complete()
	if err != nil || got.Interval != defaultInterval || got.Batch != defaultBatch {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	for _, o := range []Options{{Interval: time.Second}, {Interval: 25 * time.Hour}, {Batch: -1}, {Batch: maxBatch + 1}} {
		if _, err := o.Complete(); err == nil {
			t.Errorf("%+v is accepted", o)
		}
	}
}
