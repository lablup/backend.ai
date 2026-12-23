package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// sliceStream is a stream over the items in memory.
type sliceStream struct{ items []string }

func (s sliceStream) Total() int { return len(s.items) }

func (s sliceStream) Rows(_ context.Context, limit int) (export.Rows[string], error) {
	items := s.items
	if limit > 0 && limit < len(items) {
		items = items[:limit]
	}
	return &sliceRows{items: items, at: -1}, nil
}

type sliceRows struct {
	items []string
	at    int
}

func (r *sliceRows) Next() bool   { r.at++; return r.at < len(r.items) }
func (r *sliceRows) Item() string { return r.items[r.at] }
func (r *sliceRows) Err() error   { return nil }
func (r *sliceRows) Close()       {}

// streamReader is the StreamReader of the tests.
type streamReader struct {
	req    rbac.Requirement
	stream sliceStream
	limit  int
	opened *bool
}

func (r streamReader) Requirement() rbac.Requirement { return r.req }

func (streamReader) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (streamReader) ExportOperation() rbac.Operation { return op() }

func (r streamReader) Request() export.Request {
	return export.Request{Fields: []string{"id"}, Limit: r.limit}
}

func (r streamReader) Open(context.Context, pgx.Tx, pipeline.Granted) (export.Stream[string], error) {
	if r.opened != nil {
		*r.opened = true
	}
	return r.stream, nil
}

// cancelled is a context whose request is already over.
type cancelled struct{ context.Context }

func (cancelled) Err() error { return context.Canceled }

func (cancelled) Done() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

// collect is a sink that keeps what it is given.
type collect struct {
	began     bool
	total     int
	items     []string
	beginFail error
	endFail   error
}

func (c *collect) Begin(total int) error {
	if c.beginFail != nil {
		return c.beginFail
	}
	c.began, c.total = true, total
	return nil
}

func (c *collect) End() error { return c.endFail }

func (c *collect) Write(item string) error {
	c.items = append(c.items, item)
	return nil
}

func TestReadStream(t *testing.T) {
	tdb := newTestDB(t)
	items := streamReader{req: globalReq(), stream: sliceStream{items: []string{"a", "b", "c"}}}
	t.Run("a granted export writes every row and one audit entry", func(t *testing.T) {
		h := tdb.harness(t)
		var sink collect
		if err := pipeline.ReadStream(ctxOf(rbac.Superadmin), h.env, items, &sink); err != nil {
			t.Fatal(err)
		}
		if !sink.began || sink.total != 3 || len(sink.items) != 3 {
			t.Fatalf("sink = %+v, want the total 3 and three rows", sink)
		}
		wantResults(t, h, audit.Succeeded)
		wantLogCount(t, h, 1)
	})
	t.Run("a limit cuts the rows and the entry counts the rows sent", func(t *testing.T) {
		h := tdb.harness(t)
		r := items
		r.limit = 2
		var sink collect
		if err := pipeline.ReadStream(ctxOf(rbac.Superadmin), h.env, r, &sink); err != nil {
			t.Fatal(err)
		}
		if sink.total != 3 || len(sink.items) != 2 {
			t.Fatalf("sink = %+v, want the total 3 and two rows", sink)
		}
		wantLogCount(t, h, 1)
	})
	t.Run("a refused user gets no stream and no entry", func(t *testing.T) {
		h := tdb.harness(t)
		opened := false
		r := items
		r.opened = &opened
		var sink collect
		err := pipeline.ReadStream(ctxOf(rbac.User), h.env, r, &sink)
		wantCode(t, err, "domain_update_forbidden")
		if opened || sink.began {
			t.Fatal("the stream was opened after a refusal")
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a scope the user cannot read is refused and leaves no entry", func(t *testing.T) {
		h := tdb.harness(t)
		scope := newID().Runtime()
		opened := false
		r := items
		r.req = rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op()}, Scopes: []entity.RuntimeID{scope}}
		r.opened = &opened
		var sink collect
		err := pipeline.ReadStream(ctxOf(rbac.User), h.env, r, &sink)
		wantCode(t, err, "domain_update_forbidden")
		if opened || sink.began {
			t.Fatal("the stream was opened after a refusal")
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a scope the user reads is exported with one entry", func(t *testing.T) {
		h := tdb.harness(t)
		scope := newID()
		h.grants.governed[scope.Runtime()] = rbac.PermissionUpdate
		r := items
		r.req = rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: op()}, Scopes: []entity.RuntimeID{scope.Runtime()}}
		var sink collect
		if err := pipeline.ReadStream(ctxOf(rbac.User), h.env, r, &sink); err != nil {
			t.Fatal(err)
		}
		if len(sink.items) != 3 {
			t.Fatalf("rows = %v, want three", sink.items)
		}
		wantLogCount(t, h, 1)
	})
	t.Run("a refusal of Begin leaves no entry and no row", func(t *testing.T) {
		h := tdb.harness(t)
		sink := collect{beginFail: ErrBody}
		err := pipeline.ReadStream(ctxOf(rbac.Superadmin), h.env, items, &sink)
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v, want the Begin error", err)
		}
		if len(sink.items) != 0 {
			t.Fatalf("rows = %v, want none", sink.items)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a failed last flush leaves no entry", func(t *testing.T) {
		h := tdb.harness(t)
		sink := collect{endFail: ErrBody}
		err := pipeline.ReadStream(ctxOf(rbac.Superadmin), h.env, items, &sink)
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v, want the End error", err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a cancelled request stops before the stream and leaves no entry", func(t *testing.T) {
		h := tdb.harness(t)
		ctx := cancelled{ctxOf(rbac.Superadmin)}
		opened := false
		r := items
		r.opened = &opened
		var sink collect
		if err := pipeline.ReadStream(ctx, h.env, r, &sink); err == nil {
			t.Fatal("a cancelled request was exported")
		}
		if opened || sink.began {
			t.Fatal("the stream was opened after the cancellation")
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a request with no actor is refused", func(t *testing.T) {
		h := tdb.harness(t)
		var sink collect
		err := pipeline.ReadStream(requestOnly(), h.env, items, &sink)
		wantCode(t, err, "domain_update_unauthorized")
		wantLogCount(t, h, 0)
	})
	t.Run("a failure to record is returned", func(t *testing.T) {
		h := tdb.harness(t)
		h.rec.failWith = ErrAudit
		var sink collect
		err := pipeline.ReadStream(ctxOf(rbac.Superadmin), h.env, items, &sink)
		if !errors.Is(err, ErrAudit) {
			t.Fatalf("got %v, want the audit error", err)
		}
	})
}
