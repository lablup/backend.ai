package revisionportsjob

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

type fakeStore struct {
	rows   []deployment.PortlessRevision
	fails  map[deployment.RevisionID]bool
	filled map[deployment.RevisionID]deployment.Serving
	pages  int
}

func (f *fakeStore) Portless(_ context.Context, after deployment.RevisionID, limit int) ([]deployment.PortlessRevision, error) {
	f.pages++
	var out []deployment.PortlessRevision
	for _, r := range f.rows {
		if r.ID.UUID().String() > after.UUID().String() && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) Fill(_ context.Context, id deployment.RevisionID, s deployment.Serving) (bool, error) {
	if f.fails[id] {
		return false, errors.New("write failed")
	}
	f.filled[id] = s
	return true, nil
}

type fakeClock struct{}

func (fakeClock) Now() time.Time                       { return time.Unix(0, 0) }
func (fakeClock) After(time.Duration) <-chan time.Time { return nil }

// One pass reads every page; a revision that is not valid, has no definition in the database or
// cannot be written does not stop the others.
func TestOnceFillsPastBadRevisions(t *testing.T) {
	const port = `{"models": [{"service": {"port": 8000}}]}`
	revision := func(n byte, def string, readsFiles bool) deployment.PortlessRevision {
		return deployment.PortlessRevision{
			ID: entity.NewFieldID[deployment.RevisionKind](uuid.UUID{15: n}), Default: json.RawMessage(def), ReadsFiles: readsFiles,
		}
	}
	f := &fakeStore{
		rows: []deployment.PortlessRevision{
			revision(1, `{"models": 1}`, false), revision(2, port, true), revision(3, `{}`, false),
			revision(4, port, false), revision(5, port, false),
		},
		filled: map[deployment.RevisionID]deployment.Serving{},
	}
	f.fails = map[deployment.RevisionID]bool{f.rows[3].ID: true}
	j, err := New(f, Options{Batch: 2}, fakeClock{})
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Once(t.Context()); err == nil {
		t.Error("the failed write is not reported")
	}
	if len(f.filled) != 1 || f.filled[f.rows[4].ID].Ports[0].Port != 8000 || f.pages != 3 {
		t.Errorf("filled = %v, pages = %d", f.filled, f.pages)
	}
}

func TestOptions(t *testing.T) {
	if o, err := (Options{}).Complete(); err != nil || o.Interval != defaultInterval || o.Batch != defaultBatch {
		t.Errorf("defaults = %+v %v", o, err)
	}
	for _, o := range []Options{{Interval: time.Second}, {Batch: 1001}, {Batch: -1}} {
		if _, err := o.Complete(); err == nil {
			t.Errorf("%+v: no error", o)
		}
	}
}
