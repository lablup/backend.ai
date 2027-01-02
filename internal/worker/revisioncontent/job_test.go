package revisioncontentjob

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

type fakeStore struct {
	ids, completed []deployment.RevisionID
	failing        deployment.RevisionID
}

func (f *fakeStore) Incomplete(_ context.Context, after deployment.RevisionID, limit int) ([]deployment.RevisionID, error) {
	start := 0
	if i := slices.Index(f.ids, after); i >= 0 {
		start = i + 1
	}
	return f.ids[start:min(start+limit, len(f.ids))], nil
}

func (f *fakeStore) Complete(_ context.Context, id deployment.RevisionID) (string, error) {
	if id == f.failing {
		return "", errors.New("no image")
	}
	f.completed = append(f.completed, id)
	return "", nil
}

func TestOnceGoesPastAFailedRevisionOverEveryBatch(t *testing.T) {
	ids := make([]deployment.RevisionID, 3)
	for i := range ids {
		ids[i] = entity.NewFieldID[deployment.RevisionKind](uuid.UUID{15: byte(i + 1)})
	}
	store := &fakeStore{ids: ids, failing: ids[0]}
	job, err := New(store, Options{Batch: 2}, reconcile.SystemClock{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err == nil {
		t.Error("err = nil, want the error of the failed revision")
	}
	if !slices.Equal(store.completed, ids[1:]) {
		t.Errorf("completed = %v, want %v", store.completed, ids[1:])
	}
}
