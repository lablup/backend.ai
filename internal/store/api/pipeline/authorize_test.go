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
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func queryOp() rbac.Operation {
	return rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead, ActionName: "query_domain_metrics", CodeOperation: errcode.Search}
}

func scopeQueryReq(scope entity.DomainID) rbac.Requirement {
	return rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: queryOp()}, Scopes: []entity.RuntimeID{scope.Runtime()}}
}

func monitorReq() rbac.Requirement {
	return rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp{Operation: queryOp()}}
}

// txGrants keeps the transaction of every read of the permission graph.
type txGrants struct {
	*grants
	txs *[]pgx.Tx
}

func (g txGrants) Owned(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	*g.txs = append(*g.txs, tx)
	return g.grants.Owned(ctx, tx, p, ids)
}

func (g txGrants) Governed(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	*g.txs = append(*g.txs, tx)
	return g.grants.Governed(ctx, tx, p, q)
}

// asked is what an Authorize call did with its body.
type asked struct {
	reads    int
	readable pipeline.Readable
	tx       pgx.Tx
	pages    []int
}

type wholeQuery struct {
	req  rbac.Requirement
	got  *asked
	fail error
}

func (q wholeQuery) Requirement() rbac.Requirement { return q.req }

func (wholeQuery) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (q wholeQuery) Read(_ context.Context, tx pgx.Tx, readable pipeline.Readable) (string, error) {
	q.got.reads++
	q.got.readable, q.got.tx = readable, tx
	return "v", q.fail
}

type narrowedQuery struct {
	wholeQuery
	in pipeline.Candidates
}

func (q narrowedQuery) Candidates() pipeline.Candidates { return q.in }

// pager serves ids in order and keeps the limit of every page.
type pager struct {
	ids  []entity.RuntimeID
	at   int
	got  *asked
	fail error
}

func (p *pager) Next(_ context.Context, _ pgx.Tx, limit int) ([]entity.RuntimeID, error) {
	p.got.pages = append(p.got.pages, limit)
	if p.fail != nil {
		return nil, p.fail
	}
	page := p.ids[p.at:min(p.at+limit, len(p.ids))]
	p.at += len(page)
	return page, nil
}

// bounds are the numbers of a Candidates.
type bounds struct{ page, allowed, decided int }

func narrowed(req rbac.Requirement, got *asked, ids []entity.RuntimeID, b bounds) narrowedQuery {
	return narrowedQuery{
		wholeQuery: wholeQuery{req: req, got: got},
		in: pipeline.Candidates{
			Op: rbac.BulkOp{Operation: queryOp()}, Pages: &pager{ids: ids, got: got},
			PageSize: b.page, MaxAllowed: b.allowed, MaxDecided: b.decided,
		},
	}
}

func candidateIDs(n int) []entity.RuntimeID {
	ids := make([]entity.RuntimeID, n)
	for i := range ids {
		ids[i] = newID().Runtime()
	}
	return ids
}

func grantRead(h *harness, ids ...entity.RuntimeID) {
	for _, id := range ids {
		h.grants.owned[id] = rbac.PermissionRead
	}
}

func TestAuthorize(t *testing.T) {
	tdb := newTestDB(t)
	wide := bounds{page: 2, allowed: 10, decided: 10}
	scope := newID()
	t.Run("the READ of the scope allows the whole query and lists no candidate", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.governed[scope.Runtime()] = rbac.PermissionRead
		var got asked
		v, err := pipeline.Authorize(ctxOf(rbac.User), h.env, narrowed(scopeQueryReq(scope), &got, candidateIDs(3), wide))
		if err != nil || v != "v" || !got.readable.All || got.reads != 1 || len(got.pages) != 0 {
			t.Fatalf("got %q, %v, %+v", v, err, got)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a refused scope allows the candidates the user holds the bit on", func(t *testing.T) {
		h := tdb.harness(t)
		ids := candidateIDs(5)
		grantRead(h, ids[0], ids[3])
		var got asked
		_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, narrowed(scopeQueryReq(scope), &got, ids, wide))
		if err != nil || got.readable.All || !slices.Equal(got.readable.IDs, []entity.RuntimeID{ids[0], ids[3]}) {
			t.Fatalf("got %v, %+v", err, got)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("no readable candidate is an empty list, read in the transaction of the decision", func(t *testing.T) {
		h := tdb.harness(t)
		var txs []pgx.Tx
		h.env.Gate = rbacstore.NewGate(txGrants{grants: h.grants, txs: &txs}, rbacstore.Singletons{Global: h.global})
		var got asked
		_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, narrowed(scopeQueryReq(scope), &got, candidateIDs(3), wide))
		if err != nil || got.reads != 1 || got.readable.All || len(got.readable.IDs) != 0 {
			t.Fatalf("got %v, %+v", err, got)
		}
		// The scope and two pages.
		if len(txs) != 3 || slices.ContainsFunc(txs, func(tx pgx.Tx) bool { return tx != got.tx }) {
			t.Fatalf("the decisions and the read are not of one transaction: %d decisions", len(txs))
		}
		wantLogCount(t, h, 0)
	})
	for name, tc := range map[string]struct {
		candidates, granted int
		b                   bounds
		allowed             int
		pages               []int
		refused             bool
	}{
		"as many decided as the limit pass":             {candidates: 4, granted: 1, b: bounds{page: 3, allowed: 10, decided: 4}, allowed: 1, pages: []int{3, 2}},
		"one decided over the limit is invalid input":   {candidates: 5, granted: 0, b: bounds{page: 3, allowed: 10, decided: 4}, pages: []int{3, 2}, refused: true},
		"as many allowed as the limit are listed":       {candidates: 3, granted: 3, b: bounds{page: 2, allowed: 3, decided: 10}, allowed: 3, pages: []int{2, 2}},
		"one over the allowed limit stops the decision": {candidates: 8, granted: 8, b: bounds{page: 3, allowed: 2, decided: 10}, allowed: 3, pages: []int{3}},
		"no candidate is an empty list":                 {b: bounds{page: 3, allowed: 2, decided: 10}, pages: []int{3}},
	} {
		t.Run(name, func(t *testing.T) {
			h := tdb.harness(t)
			ids := candidateIDs(tc.candidates)
			grantRead(h, ids[:tc.granted]...)
			var got asked
			_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, narrowed(scopeQueryReq(scope), &got, ids, tc.b))
			if !slices.Equal(got.pages, tc.pages) {
				t.Fatalf("pages = %v, want %v", got.pages, tc.pages)
			}
			if tc.refused {
				wantCode(t, err, "domain_search_bad-request")
				if got.reads != 0 {
					t.Fatal("the body ran")
				}
				return
			}
			if err != nil || got.reads != 1 || len(got.readable.IDs) != tc.allowed {
				t.Fatalf("got %v, %+v, want %d allowed", err, got, tc.allowed)
			}
		})
	}
	t.Run("a query over the limit is refused with OverDecided", func(t *testing.T) {
		h := tdb.harness(t)
		var got asked
		q := narrowed(scopeQueryReq(scope), &got, candidateIDs(2), bounds{page: 2, allowed: 10, decided: 1})
		q.in.OverDecided = ErrBody
		if _, err := pipeline.Authorize(ctxOf(rbac.User), h.env, q); !errors.Is(err, ErrBody) || got.reads != 0 {
			t.Fatalf("got %v, %+v", err, got)
		}
	})
	t.Run("a query with no candidates is refused with the scope", func(t *testing.T) {
		h := tdb.harness(t)
		var got asked
		_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, wholeQuery{req: scopeQueryReq(scope), got: &got})
		wantCode(t, err, "domain_search_forbidden")
		if got.reads != 0 {
			t.Fatal("the body ran")
		}
		wantLogCount(t, h, 0)
	})
	t.Run("the READ of one entity allows the whole query", func(t *testing.T) {
		h := tdb.harness(t)
		id := newID()
		grantRead(h, id.Runtime())
		var got asked
		req := rbac.SingleRequirement{Op: rbac.SingleOp{Operation: queryOp()}, ID: id.Runtime()}
		if _, err := pipeline.Authorize(ctxOf(rbac.User), h.env, wholeQuery{req: req, got: &got}); err != nil || !got.readable.All {
			t.Fatalf("got %v, %+v", err, got)
		}
	})
	for name, tc := range map[string]struct {
		role   rbac.SystemRole
		global bool
		passes bool
	}{
		"superadmin":       {role: rbac.Superadmin, passes: true},
		"monitor":          {role: rbac.Monitor, passes: true},
		"an ordinary user": {role: rbac.User},
		"a user with the READ of the global singleton": {role: rbac.User, global: true},
	} {
		t.Run("the superadmin and monitor requirement: "+name, func(t *testing.T) {
			h := tdb.harness(t)
			if tc.global {
				h.grants.governed[h.global] = rbac.PermissionRead
			}
			var got asked
			_, err := pipeline.Authorize(ctxOf(tc.role), h.env, wholeQuery{req: monitorReq(), got: &got})
			if tc.passes {
				if err != nil || !got.readable.All {
					t.Fatalf("got %v, %+v", err, got)
				}
				return
			}
			wantCode(t, err, "domain_search_forbidden")
		})
	}
	t.Run("a request that acts as another user is decided for that user", func(t *testing.T) {
		h := tdb.harness(t)
		requester := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](newID().UUID()), Role: rbac.Superadmin}
		actedAs := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](newID().UUID()), Role: rbac.User}
		ctx := requestctx.WithActor(requestOnly(), requestctx.UserActor(requester, actedAs))
		var got asked
		_, err := pipeline.Authorize(ctx, h.env, wholeQuery{req: monitorReq(), got: &got})
		wantCode(t, err, "domain_search_forbidden")
	})
	t.Run("a request with no acting user is unauthorized", func(t *testing.T) {
		h := tdb.harness(t)
		var got asked
		_, err := pipeline.Authorize(requestOnly(), h.env, narrowed(scopeQueryReq(scope), &got, nil, wide))
		wantCode(t, err, "domain_search_unauthorized")
		if got.reads != 0 || len(got.pages) != 0 {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("an error of the pager or of the body is returned", func(t *testing.T) {
		h := tdb.harness(t)
		var got asked
		q := narrowed(scopeQueryReq(scope), &got, nil, wide)
		q.in.Pages = &pager{got: &got, fail: ErrBody}
		if _, err := pipeline.Authorize(ctxOf(rbac.User), h.env, q); !errors.Is(err, ErrBody) || got.reads != 0 {
			t.Fatalf("got %v, %+v", err, got)
		}
		_, err := pipeline.Authorize(ctxOf(rbac.Superadmin), h.env, wholeQuery{req: monitorReq(), got: &got, fail: ErrBody})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v, want the body error", err)
		}
	})
	t.Run("an error of the requirement that is not a refusal lists no candidate", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.failWith = ErrBody
		var got asked
		_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, narrowed(scopeQueryReq(scope), &got, nil, wide))
		if !errors.Is(err, ErrBody) || got.reads != 0 || len(got.pages) != 0 {
			t.Fatalf("got %v, %+v", err, got)
		}
	})
	for name, spoil := range map[string]func(*pipeline.Candidates){
		"not a READ":   func(c *pipeline.Candidates) { c.Op = rbac.BulkOp{Operation: op()} },
		"no page size": func(c *pipeline.Candidates) { c.PageSize = 0 },
		"no allowed":   func(c *pipeline.Candidates) { c.MaxAllowed = 0 },
		"no decided":   func(c *pipeline.Candidates) { c.MaxDecided = -1 },
		"no pager":     func(c *pipeline.Candidates) { c.Pages = nil },
	} {
		t.Run("invalid candidates are rejected: "+name, func(t *testing.T) {
			h := tdb.harness(t)
			var got asked
			q := narrowed(scopeQueryReq(scope), &got, candidateIDs(1), wide)
			spoil(&q.in)
			_, err := pipeline.Authorize(ctxOf(rbac.User), h.env, q)
			if err == nil || errors.Is(err, errcode.Forbidden) || got.reads != 0 || len(got.pages) != 0 {
				t.Fatalf("got %v, %+v", err, got)
			}
		})
	}
	t.Run("a requirement that is not a READ is rejected", func(t *testing.T) {
		h := tdb.harness(t)
		write := rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp{Operation: op()}}
		var got asked
		_, err := pipeline.Authorize(ctxOf(rbac.Superadmin), h.env, wholeQuery{req: write, got: &got})
		if err == nil || got.reads != 0 {
			t.Fatalf("got %v, %+v", err, got)
		}
		if err := h.env.Gate.MonitorRead(ctxOf(rbac.Superadmin), write.Op); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("got %v, want Forbidden", err)
		}
		_, err = pipeline.Write(ctxOf(rbac.Superadmin), h.env, testWriter[string]{req: monitorReq(), body: func(context.Context, pgx.Tx) (string, error) { return "", nil }})
		if err == nil {
			t.Fatal("a write took the requirement")
		}
		wantLogCount(t, h, 0)
	})
}
