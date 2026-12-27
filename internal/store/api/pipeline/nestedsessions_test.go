package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// nestedSessionsReader answers its parents and records the condition it got.
type nestedSessionsReader[I pipeline.ID] struct {
	op      rbac.BulkOp
	parents []I
	ran     *bool
	got     *search.Cond
}

func (r nestedSessionsReader[I]) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: r.op}
}

func (nestedSessionsReader[I]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r nestedSessionsReader[I]) Parents() []I { return r.parents }

func (r nestedSessionsReader[I]) Read(_ context.Context, _ pgx.Tx, parents []I, readable search.Cond) ([]I, error) {
	*r.ran, *r.got = true, readable
	return parents, nil
}

func sessionsOp(perm rbac.Permission, selfOnly bool) rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: "domain", Permission: perm, SelfOnly: selfOnly, ActionName: "list_domain_sessions", CodeOperation: errcode.Search,
	}}
}

func TestReadNestedSessions(t *testing.T) {
	tdb := newTestDB(t)
	type result struct {
		res  query.Partial[entity.DomainID, entity.DomainID]
		ran  bool
		cond search.Cond
		err  error
	}
	run := func(h *harness, ctx context.Context, op rbac.BulkOp, parents ...entity.DomainID) result {
		var o result
		o.res, o.err = pipeline.ReadNestedSessions(ctx, h.env, nestedSessionsReader[entity.DomainID]{op: op, parents: parents, ran: &o.ran, got: &o.cond})
		return o
	}
	a := newID()
	read := sessionsOp(rbac.PermissionRead, false)

	t.Run("a user takes a condition", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.owned[a.Runtime()] = rbac.PermissionRead
		o := run(h, ctxOf(rbac.User), read, a)
		if o.err != nil || !o.ran || o.cond.IsZero() {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("a superadmin takes no condition", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, ctxOf(rbac.Superadmin), read, a)
		if o.err != nil || !o.ran || !o.cond.IsZero() {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("a permission other than READ is not decided by a condition", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		o := run(h, ctxOf(rbac.User), sessionsOp(rbac.PermissionUpdate, false), a)
		if !errors.Is(o.err, errcode.Internal) || o.ran {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("a SelfOnly operation is not decided by a condition", func(t *testing.T) {
		h := tdb.harness(t)
		user := entity.NewID[entity.UserKind](newID().UUID())
		h.grants.owned[user.Runtime()] = rbac.PermissionRead
		ran, cond := false, search.Cond{}
		_, err := pipeline.ReadNestedSessions(ctxOfUser(rbac.User, user), h.env, nestedSessionsReader[entity.UserID]{
			op: sessionsOp(rbac.PermissionRead, true), parents: []entity.UserID{user}, ran: &ran, got: &cond,
		})
		if !errors.Is(err, errcode.Internal) || ran {
			t.Fatalf("got %v, ran = %v", err, ran)
		}
	})
	t.Run("a request with no acting user is unauthorized", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, requestOnly(), read, a)
		wantCode(t, o.err, "domain_search_unauthorized")
		if o.ran {
			t.Fatal("the body ran")
		}
	})
	t.Run("a parent named twice is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		o := run(h, ctxOf(rbac.Superadmin), read, a, a)
		wantCode(t, o.err, "domain_search_bad-request")
		if o.ran {
			t.Fatal("the body ran")
		}
	})
}
