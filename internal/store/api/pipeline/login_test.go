package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// loginProbe is a LoginWriter that writes v, reports the actor of its context and records what
// rec says.
type loginProbe struct {
	v     string
	fail  bool
	actor *requestctx.Actor
	rec   pipeline.LoginRecord
}

func (w loginProbe) Write(ctx context.Context, tx pgx.Tx) (string, error) {
	if a, ok := requestctx.ActorFrom(ctx); ok {
		*w.actor = a
	}
	return write(w.v, w.fail)(ctx, tx)
}

func (w loginProbe) Record(string) pipeline.LoginRecord { return w.rec }

func loginCtx() context.Context { return requestOnly() }

func TestWriteAsLogin(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("the actor is the worker and a write with no audit records no entry", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		v := newV7String()
		got, err := pipeline.WriteAsLogin(loginCtx(), h.env, loginProbe{v: v, actor: &actor})
		if err != nil || got != v {
			t.Fatalf("got %q, %v", got, err)
		}
		if actor.Kind != requestctx.ActorKindWorker {
			t.Errorf("actor kind = %v, want worker", actor.Kind)
		}
		wantWrites(t, h, v)
		wantLogCount(t, h, 0)
	})
	t.Run("an audit entry is written in the transaction of the write, as the user of the record", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		v := newV7String()
		u := entity.NewID[entity.UserKind](newID().UUID())
		rec := pipeline.LoginRecord{User: u, Audits: []pipeline.LoginAudit{{
			Operation: op(), Kind: audit.KindScope, Targets: []entity.RuntimeID{h.global}, Scopes: []entity.RuntimeID{h.global}, Detail: "first login",
		}}}
		if _, err := pipeline.WriteAsLogin(loginCtx(), h.env, loginProbe{v: v, actor: &actor, rec: rec}); err != nil {
			t.Fatal(err)
		}
		wantWrites(t, h, v)
		wantResults(t, h, audit.Succeeded)
		if e := h.rec.entries[0]; e.Requester != u || e.ActedAs != u {
			t.Errorf("requester %v, acted as %v, want %v", e.Requester, e.ActedAs, u)
		}
		wantDescription(t, wantLogCount(t, h, 1)[0], "Success (first login)")
	})
	t.Run("an error of the body rolls the write back and records nothing", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		rec := pipeline.LoginRecord{User: entity.NewID[entity.UserKind](newID().UUID()), Audits: []pipeline.LoginAudit{{Operation: op(), Kind: audit.KindScope}}}
		_, err := pipeline.WriteAsLogin(loginCtx(), h.env, loginProbe{v: newV7String(), fail: true, actor: &actor, rec: rec})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("err = %v, want ErrBody", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("an audit entry without a request id fails the write", func(t *testing.T) {
		h := tdb.harness(t)
		var actor requestctx.Actor
		rec := pipeline.LoginRecord{User: entity.NewID[entity.UserKind](newID().UUID()), Audits: []pipeline.LoginAudit{{Operation: op(), Kind: audit.KindScope}}}
		_, err := pipeline.WriteAsLogin(context.Background(), h.env, loginProbe{v: newV7String(), actor: &actor, rec: rec})
		wantCode(t, err, "audit_create_internal")
		wantWrites(t, h)
	})
}
