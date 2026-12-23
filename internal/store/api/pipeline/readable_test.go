package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func readableOp() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: "domain", Permission: rbac.PermissionRead, ActionName: "search_readable_domains", CodeOperation: errcode.Search,
	}}
}

// readableReader answers the ids it was given as readable, and records what it was asked.
type readableReader struct {
	candidates    []entity.RuntimeID
	failWith      error
	candidatesErr error
	asked         *bool
	got           *pipeline.Readable
}

func (readableReader) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r readableReader) Candidates(context.Context, pgx.Tx) ([]entity.RuntimeID, error) {
	*r.asked = true
	return r.candidates, r.candidatesErr
}

func (r readableReader) Read(_ context.Context, _ pgx.Tx, readable pipeline.Readable) (int, error) {
	*r.got = readable
	return len(readable.IDs), r.failWith
}

func TestReadReadable(t *testing.T) {
	tdb := newTestDB(t)
	type outcome struct {
		n        int
		asked    bool
		readable pipeline.Readable
		err      error
	}
	run := func(h *harness, ctx context.Context, candidates []entity.RuntimeID, failWith error) outcome {
		var o outcome
		o.n, o.err = pipeline.ReadReadable(ctx, h.env, readableOp(), readableReader{candidates: candidates, failWith: failWith, asked: &o.asked, got: &o.readable})
		return o
	}
	a, b, c := newID(), newID(), newID()
	all := []entity.RuntimeID{c.Runtime(), a.Runtime(), b.Runtime(), a.Runtime()}

	t.Run("a user reads the candidates it holds the bit on", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.owned[a.Runtime()] = rbac.PermissionRead
		h.grants.owned[c.Runtime()] = rbac.PermissionRead | rbac.PermissionUpdate
		o := run(h, ctxOf(rbac.User), all, nil)
		if o.err != nil || o.n != 2 || o.readable.All {
			t.Fatalf("got %+v", o)
		}
		if !slices.Contains(o.readable.IDs, a.Runtime()) || !slices.Contains(o.readable.IDs, c.Runtime()) {
			t.Fatalf("readable = %v, want a and c", o.readable.IDs)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a user that holds no bit gets an empty answer, not a refusal", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		o := run(h, ctxOf(rbac.User), all, nil)
		if o.err != nil || o.n != 0 || o.readable.All || len(o.readable.IDs) != 0 {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("no candidate is an empty answer and decides nothing", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, ctxOf(rbac.User), nil, nil)
		if o.err != nil || o.n != 0 || !o.asked {
			t.Fatalf("got %+v", o)
		}
	})
	for name, role := range map[string]rbac.SystemRole{"superadmin": rbac.Superadmin, "monitor": rbac.Monitor} {
		t.Run(name+" reads every entity and lists no candidate", func(t *testing.T) {
			h := tdb.harness(t)
			o := run(h, ctxOf(role), all, nil)
			if o.err != nil || !o.readable.All || o.asked {
				t.Fatalf("got %+v", o)
			}
		})
	}
	t.Run("an error of the body is returned", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, ctxOf(rbac.Superadmin), nil, ErrBody)
		if !errors.Is(o.err, ErrBody) {
			t.Fatalf("got %v, want the body error", o.err)
		}
	})
	t.Run("an error of the candidates is returned as it is and the body does not run", func(t *testing.T) {
		h := tdb.harness(t)
		var o outcome
		o.n, o.err = pipeline.ReadReadable(ctxOf(rbac.User), h.env, readableOp(), readableReader{candidatesErr: ErrBody, asked: &o.asked, got: &o.readable})
		if !errors.Is(o.err, ErrBody) {
			t.Fatalf("got %v, want the candidates error", o.err)
		}
		if o.readable.All || len(o.readable.IDs) != 0 {
			t.Fatalf("the body ran: %+v", o.readable)
		}
	})
	t.Run("a request with no acting user is unauthorized", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, requestOnly(), all, nil)
		wantCode(t, o.err, "domain_search_unauthorized")
		if o.asked {
			t.Fatal("the candidates were listed")
		}
	})
}
