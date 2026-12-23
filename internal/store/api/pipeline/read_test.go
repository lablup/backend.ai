package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

type readShape struct {
	name string
	run  func(h *harness, ctx context.Context, body bodyFn[string]) (string, error)
	// refused is the error code of a user that holds no bit.
	refused string
}

func readShapes() []readShape {
	return []readShape{
		{"Single", func(h *harness, ctx context.Context, body bodyFn[string]) (string, error) {
			return pipeline.Read(ctx, h.env, testReader[string]{req: singleReq(newID()), body: body})
		}, "domain_update_forbidden"},
		{"Global", func(h *harness, ctx context.Context, body bodyFn[string]) (string, error) {
			return pipeline.Read(ctx, h.env, testReader[string]{req: globalReq(), body: body})
		}, "domain_update_forbidden"},
		{"Field", func(h *harness, ctx context.Context, body bodyFn[string]) (string, error) {
			req := rbac.FieldRequirement{Owners: []rbac.SingleRequirement{singleReq(newID())}, Global: rbac.GlobalOp{Operation: op()}}
			return pipeline.Read(ctx, h.env, testReader[string]{req: req, body: body})
		}, "domain_update_bad-request"},
	}
}

func TestReadShapes(t *testing.T) {
	tdb := newTestDB(t)
	for _, shape := range readShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h := tdb.harness(t)
			got, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "v", nil })
			if err != nil || got != "v" {
				t.Fatalf("got %q, %v", got, err)
			}
			wantResults(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h := tdb.harness(t)
			called := false
			_, err := shape.run(h, ctxOf(rbac.User), func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil })
			wantCode(t, err, shape.refused)
			if called {
				t.Fatal("the body ran after a refusal")
			}
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h := tdb.harness(t)
			_, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "", ErrBody })
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the body error", err)
			}
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/no actor", func(t *testing.T) {
			h := tdb.harness(t)
			_, err := shape.run(h, requestOnly(), func(context.Context, pgx.Tx) (string, error) { return "", nil })
			wantCode(t, err, "domain_update_unauthorized")
			wantLogCount(t, h, 0)
		})
	}
}

func TestFieldRequirement(t *testing.T) {
	tdb := newTestDB(t)
	read := func(h *harness, owners ...entity.DomainID) (string, error) {
		req := rbac.FieldRequirement{Global: rbac.GlobalOp{Operation: op()}}
		for _, o := range owners {
			req.Owners = append(req.Owners, singleReq(o))
		}
		return pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: req, body: func(context.Context, pgx.Tx) (string, error) { return "v", nil }})
	}
	t.Run("every owner readable passes", func(t *testing.T) {
		h := tdb.harness(t)
		a, b := newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		h.grants.owned[b.Runtime()] = rbac.PermissionUpdate
		if got, err := read(h, a, b); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("one refused owner falls back to the global read of the rows", func(t *testing.T) {
		h := tdb.harness(t)
		a, b := newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		h.grants.governed[h.global] = rbac.PermissionUpdate
		if got, err := read(h, a, b); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("one refused owner without the global read is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		a, b := newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		_, err := read(h, a, b)
		wantCode(t, err, "domain_update_bad-request")
	})
	t.Run("no owner is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h)
		wantCode(t, err, "domain_update_bad-request")
	})
}
