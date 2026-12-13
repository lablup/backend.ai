package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

type readShape struct {
	name string
	run  func(h *harness, ctx context.Context, body pipeline.Body[string]) (string, error)
	// refused is the error code of a user that holds no bit.
	refused string
}

func readShapes() []readShape {
	return []readShape{
		{"ReadSingle", func(h *harness, ctx context.Context, body pipeline.Body[string]) (string, error) {
			return pipeline.ReadSingle(ctx, h.env, pipeline.SingleCall[entity.DomainID, string]{Op: rbac.SingleOp{Operation: op()}, ID: newID(), Body: body})
		}, "domain_update_forbidden"},
		{"ReadGlobal", func(h *harness, ctx context.Context, body pipeline.Body[string]) (string, error) {
			return pipeline.ReadGlobal(ctx, h.env, pipeline.GlobalReadCall[string]{Op: rbac.GlobalOp{Operation: op()}, Body: body})
		}, "domain_update_forbidden"},
	}
}

func TestReadShapes(t *testing.T) {
	for _, shape := range readShapes() {
		t.Run(shape.name+"/success", func(t *testing.T) {
			h := newHarness(t)
			got, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "v", nil })
			if err != nil || got != "v" {
				t.Fatalf("got %q, %v", got, err)
			}
			wantResults(t, h)
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/gate refused", func(t *testing.T) {
			h := newHarness(t)
			called := false
			_, err := shape.run(h, ctxOf(rbac.User), func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil })
			wantCode(t, err, shape.refused)
			if called {
				t.Fatal("the body ran after a refusal")
			}
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/body fails", func(t *testing.T) {
			h := newHarness(t)
			_, err := shape.run(h, ctxOf(rbac.Superadmin), func(context.Context, pgx.Tx) (string, error) { return "", ErrBody })
			if !errors.Is(err, ErrBody) {
				t.Fatalf("got %v, want the body error", err)
			}
			wantLogCount(t, h, 0)
		})
		t.Run(shape.name+"/no principal", func(t *testing.T) {
			h := newHarness(t)
			_, err := shape.run(h, requestOnly(), func(context.Context, pgx.Tx) (string, error) { return "", nil })
			wantCode(t, err, "domain_update_unauthorized")
			wantLogCount(t, h, 0)
		})
	}
}

func TestReadPublic(t *testing.T) {
	body := func(context.Context, pgx.Tx) (string, error) { return "v", nil }
	run := func(h *harness, ctx context.Context) (string, error) {
		return pipeline.ReadPublic(ctx, h.env, pipeline.PublicReadCall[string]{Op: rbac.PublicOp{Operation: op()}, Body: body})
	}
	t.Run("an authenticated user passes with no bit", func(t *testing.T) {
		h := newHarness(t)
		got, err := run(h, ctxOf(rbac.User))
		if err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("no principal is unauthorized", func(t *testing.T) {
		h := newHarness(t)
		_, err := run(h, requestOnly())
		wantCode(t, err, "domain_update_unauthorized")
	})
}

// lookupRun runs a Lookup that finds the id the case gives, or the miss.
func lookupRun(ctx context.Context, h *harness, find func() (entity.DomainID, error)) (string, error) {
	return pipeline.Lookup(ctx, h.env, pipeline.LookupCall[entity.DomainID, string]{
		Op: rbac.SingleOp{Operation: op()},
		Find: func(context.Context, pgx.Tx) (entity.DomainID, error) {
			return find()
		},
		Body: func(context.Context, pgx.Tx, entity.DomainID) (string, error) { return "v", nil },
	})
}

func notFound() error { return errcode.NewEntity("domain", errcode.Read, errcode.NotFound) }

func TestLookup(t *testing.T) {
	t.Run("a key the user may read is found", func(t *testing.T) {
		h, id := newHarness(t), newID()
		h.grants.owned[id.Runtime()] = rbac.PermissionUpdate
		got, err := lookupRun(ctxOf(rbac.User), h, func() (entity.DomainID, error) { return id, nil })
		if err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a missing key and a refused key are the same error", func(t *testing.T) {
		h, id := newHarness(t), newID()
		_, missing := lookupRun(ctxOf(rbac.User), h, func() (entity.DomainID, error) { return entity.DomainID{}, notFound() })
		_, denied := lookupRun(ctxOf(rbac.User), h, func() (entity.DomainID, error) { return id, nil })
		wantCode(t, missing, "domain_update_bad-request")
		wantCode(t, denied, "domain_update_bad-request")
		if missing.Error() != denied.Error() {
			t.Fatalf("the answers differ: %q and %q", missing, denied)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a superadmin gets the miss as not found", func(t *testing.T) {
		h := newHarness(t)
		_, err := lookupRun(ctxOf(rbac.Superadmin), h, func() (entity.DomainID, error) { return entity.DomainID{}, notFound() })
		if !errors.Is(err, errcode.NotFound) {
			t.Fatalf("got %v, want not found", err)
		}
	})
	t.Run("another error of the find is returned as it is", func(t *testing.T) {
		h := newHarness(t)
		_, err := lookupRun(ctxOf(rbac.User), h, func() (entity.DomainID, error) { return entity.DomainID{}, ErrBody })
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no principal is unauthorized and finds nothing", func(t *testing.T) {
		h := newHarness(t)
		called := false
		_, err := lookupRun(requestOnly(), h, func() (entity.DomainID, error) { called = true; return newID(), nil })
		wantCode(t, err, "domain_update_unauthorized")
		if called {
			t.Fatal("the key was resolved without a principal")
		}
	})
}

func lookupBulkRun(ctx context.Context, h *harness, find func() ([]entity.DomainID, error)) (string, error) {
	return pipeline.LookupBulk(ctx, h.env, pipeline.LookupBulkCall[entity.DomainID, string]{
		Op: rbac.BulkOp{Operation: op()},
		Find: func(context.Context, pgx.Tx) ([]entity.DomainID, error) {
			return find()
		},
		Body: func(context.Context, pgx.Tx, []entity.DomainID) (string, error) { return "v", nil },
	})
}

func TestLookupBulk(t *testing.T) {
	t.Run("keys the user may read are found", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID()}
		for _, id := range ids {
			h.grants.owned[id.Runtime()] = rbac.PermissionUpdate
		}
		got, err := lookupBulkRun(ctxOf(rbac.User), h, func() ([]entity.DomainID, error) { return ids, nil })
		if err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("a missing key and a refused key are the same error", func(t *testing.T) {
		h, readable, refused := newHarness(t), newID(), newID()
		h.grants.owned[readable.Runtime()] = rbac.PermissionUpdate
		_, missing := lookupBulkRun(ctxOf(rbac.User), h, func() ([]entity.DomainID, error) { return nil, notFound() })
		_, denied := lookupBulkRun(ctxOf(rbac.User), h, func() ([]entity.DomainID, error) {
			return []entity.DomainID{readable, refused}, nil
		})
		wantCode(t, missing, "domain_update_bad-request")
		wantCode(t, denied, "domain_update_bad-request")
		if missing.Error() != denied.Error() {
			t.Fatalf("the answers differ: %q and %q", missing, denied)
		}
	})
	t.Run("a superadmin gets the miss as not found", func(t *testing.T) {
		h := newHarness(t)
		_, err := lookupBulkRun(ctxOf(rbac.Superadmin), h, func() ([]entity.DomainID, error) { return nil, notFound() })
		if !errors.Is(err, errcode.NotFound) {
			t.Fatalf("got %v, want not found", err)
		}
	})
	t.Run("a key found twice is an input error", func(t *testing.T) {
		h, id := newHarness(t), newID()
		_, err := lookupBulkRun(ctxOf(rbac.Superadmin), h, func() ([]entity.DomainID, error) { return []entity.DomainID{id, id}, nil })
		wantCode(t, err, "domain_update_bad-request")
	})
	t.Run("no principal is unauthorized", func(t *testing.T) {
		h := newHarness(t)
		_, err := lookupBulkRun(requestOnly(), h, func() ([]entity.DomainID, error) { return nil, nil })
		wantCode(t, err, "domain_update_unauthorized")
	})
}
