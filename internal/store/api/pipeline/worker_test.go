package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// workerProbe is a WorkerWriter that writes v and reports the actor of its context.
type workerProbe struct {
	v     string
	fail  bool
	actor *requestctx.Actor
}

func (w workerProbe) Write(ctx context.Context, tx pgx.Tx) (string, error) {
	if a, ok := requestctx.ActorFrom(ctx); ok {
		*w.actor = a
	}
	return write(w.v, w.fail)(ctx, tx)
}

func TestWriteAsWorker(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("the actor is the worker and no audit entry is recorded", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		v := newV7String()
		got, err := pipeline.WriteAsWorker(t.Context(), h.env, workerProbe{v: v, actor: &actor})
		if err != nil || got != v {
			t.Fatalf("got %q, %v", got, err)
		}
		if actor.Kind != requestctx.ActorKindWorker {
			t.Errorf("actor kind = %v, want worker", actor.Kind)
		}
		wantWrites(t, h, v)
		wantLogCount(t, h, 0)
		if len(h.rec.entries) != 0 {
			t.Errorf("recorded %d entries, want 0", len(h.rec.entries))
		}
	})
	t.Run("an error rolls the write back", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		_, err := pipeline.WriteAsWorker(t.Context(), h.env, workerProbe{v: newV7String(), fail: true, actor: &actor})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("err = %v, want ErrBody", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
}
