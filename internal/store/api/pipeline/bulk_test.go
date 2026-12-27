package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// bulkRun runs a Bulk of ids. The body writes the id and fails for the ids in failing.
func bulkRun(ctx context.Context, h *harness, ids []entity.DomainID, failing ...entity.DomainID) (query.Partial[entity.DomainID, entity.DomainID], error) {
	return pipeline.WriteBulk(ctx, h.env, testBulk[entity.DomainID, entity.DomainID]{
		req:     bulkReq(rbac.BulkEntities),
		items:   ids,
		targets: domainTargets,
		apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
			if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, id.String()); err != nil {
				return id, err
			}
			if slices.Contains(failing, id) {
				return id, ErrBody
			}
			return id, nil
		},
	})
}

// learnedBulk is a testBulk whose item learns an audit target from its result.
type learnedBulk struct {
	testBulk[entity.DomainID, entity.DomainID]
	learned entity.DomainID
}

func (b learnedBulk) AuditTargets(entity.DomainID, entity.DomainID) []entity.RuntimeID {
	return []entity.RuntimeID{b.learned.Runtime()}
}

func TestBulkAuditTargeterAddsTheLearnedTargets(t *testing.T) {
	h := newHarness(t)
	ids := []entity.DomainID{newID(), newID()}
	learned := newID()
	base := testBulk[entity.DomainID, entity.DomainID]{
		req:     bulkReq(rbac.BulkEntities),
		items:   ids,
		targets: domainTargets,
		apply:   func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) { return id, nil },
	}
	if _, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, learnedBulk{testBulk: base, learned: learned}); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		wantTargets(t, h.rec.entries[i], id.Runtime(), learned.Runtime())
	}
}

func TestBulkAuditTargetsNameEachEntityOnce(t *testing.T) {
	h := newHarness(t)
	id := newID()
	base := testBulk[entity.DomainID, entity.DomainID]{
		req:     bulkReq(rbac.BulkEntities),
		items:   []entity.DomainID{id},
		targets: domainTargets,
		apply:   func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) { return id, nil },
	}
	if _, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, learnedBulk{testBulk: base, learned: id}); err != nil {
		t.Fatal(err)
	}
	wantTargets(t, h.rec.entries[0], id.Runtime())
	wantLogCount(t, h, 1)
}

func idStrings(ids ...entity.DomainID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

func TestBulk(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("success keeps the request order", func(t *testing.T) {
		h := tdb.harness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, ids)
		if err != nil || !slices.Equal(res.Successes, ids) || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantWrites(t, h, idStrings(ids...)...)
		wantResults(t, h, audit.Succeeded, audit.Succeeded, audit.Succeeded)
		for i, id := range ids {
			wantTargets(t, h.rec.entries[i], id.Runtime())
		}
		rows := wantLogCount(t, h, 3)
		for _, row := range rows {
			wantRow(t, row, "bulk", "success")
			if row.ActionID != h.rec.entries[0].ActionID {
				t.Fatalf("the rows of one run have the action ids %s and %s", row.ActionID, h.rec.entries[0].ActionID)
			}
		}
	})
	t.Run("a failed item is undone and the others stay", func(t *testing.T) {
		h := tdb.harness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, ids, ids[1])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []entity.DomainID{ids[0], ids[2]}) || len(res.Failed) != 1 || res.Failed[0].ID != ids[1] || !errors.Is(res.Failed[0].Err, ErrBody) {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h, idStrings(ids[0], ids[2])...)
		wantResults(t, h, audit.Succeeded, audit.Failed, audit.Succeeded)
		wantTargets(t, h.rec.entries[1], ids[1].Runtime())
		statuses := map[string]int{}
		for _, row := range wantLogCount(t, h, 3) {
			statuses[row.Status]++
		}
		if statuses["success"] != 2 || statuses["error"] != 1 {
			t.Fatalf("row statuses = %v", statuses)
		}
	})
	t.Run("some denied: the others run and the denied one is a refusal", func(t *testing.T) {
		h := tdb.harness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		h.grants.owned[ids[0].Runtime()] = rbac.PermissionUpdate
		h.grants.owned[ids[2].Runtime()] = rbac.PermissionUpdate
		res, err := bulkRun(ctxOf(rbac.User), h, ids)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []entity.DomainID{ids[0], ids[2]}) || len(res.Failed) != 1 || res.Failed[0].ID != ids[1] {
			t.Fatalf("got %+v", res)
		}
		wantCode(t, res.Failed[0].Err, "domain_update_forbidden")
		wantWrites(t, h, idStrings(ids[0], ids[2])...)
		wantResults(t, h, audit.Succeeded, audit.Refused, audit.Succeeded)
		wantLogCount(t, h, 3)
	})
	t.Run("all denied: no body runs and every item is a refusal", func(t *testing.T) {
		h := tdb.harness(t)
		ids := []entity.DomainID{newID(), newID()}
		res, err := bulkRun(ctxOf(rbac.User), h, ids)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("got %+v, %v", res, err)
		}
		for i, f := range res.Failed {
			if f.ID != ids[i] {
				t.Fatalf("failure %d is %s, want %s", i, f.ID, ids[i])
			}
			wantCode(t, f.Err, "domain_update_forbidden")
		}
		wantWrites(t, h)
		wantResults(t, h, audit.Refused, audit.Refused)
		for _, row := range wantLogCount(t, h, 2) {
			wantRow(t, row, "bulk", "denied")
		}
	})
	t.Run("no id is an empty result with no entry", func(t *testing.T) {
		h := tdb.harness(t)
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, nil)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("an id named twice is an input error with no entry and no write", func(t *testing.T) {
		h := tdb.harness(t)
		id := newID()
		_, err := bulkRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{id, newID(), id})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("no actor fails the whole call with no entry", func(t *testing.T) {
		h := tdb.harness(t)
		res, err := bulkRun(requestOnly(), h, []entity.DomainID{newID()})
		wantCode(t, err, "domain_update_unauthorized")
		if len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("the decision fails: the whole call fails", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.failWith = ErrBody
		_, err := bulkRun(ctxOf(rbac.User), h, []entity.DomainID{newID()})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("audit write fails", func(t *testing.T) {
		h := tdb.harness(t)
		h.rec.failWith = ErrAudit
		_, err := bulkRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{newID()})
		if !errors.Is(err, ErrAudit) {
			t.Fatalf("got %v, want the audit error", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
}

type endsPair struct{ from, to entity.DomainID }

func newPair() endsPair { return endsPair{from: newID(), to: newID()} }

// relationBulkRun runs a RelationBulk of pairs. The body writes the pair and fails for the
// pairs in failing.
func relationBulkRun(ctx context.Context, h *harness, pairs []endsPair, failing ...endsPair) (query.Partial[endsPair, endsPair], error) {
	return pipeline.WriteBulk(ctx, h.env, testBulk[endsPair, endsPair]{
		req:     bulkReq(rbac.BulkRelations),
		items:   pairs,
		targets: func(p endsPair) []entity.RuntimeID { return []entity.RuntimeID{p.from.Runtime(), p.to.Runtime()} },
		apply: func(ctx context.Context, tx pgx.Tx, p endsPair) (endsPair, error) {
			if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, p.from.String()+p.to.String()); err != nil {
				return p, err
			}
			if slices.Contains(failing, p) {
				return p, ErrBody
			}
			return p, nil
		},
	})
}

func pairStrings(pairs ...endsPair) []string {
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.from.String() + p.to.String()
	}
	slices.Sort(out)
	return out
}

func TestRelationBulk(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("success keeps the request order and writes one relation row per pair with both ends as scopes", func(t *testing.T) {
		h := tdb.harness(t)
		pairs := []endsPair{newPair(), newPair(), newPair()}
		res, err := relationBulkRun(ctxOf(rbac.Superadmin), h, pairs)
		if err != nil || !slices.Equal(res.Successes, pairs) || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantWrites(t, h, pairStrings(pairs...)...)
		wantResults(t, h, audit.Succeeded, audit.Succeeded, audit.Succeeded)
		rows := wantLogCount(t, h, 3)
		for i, row := range rows {
			wantRow(t, row, "relation", "success")
			wantNoEntity(t, row, "")
			if row.ActionID != h.rec.entries[0].ActionID {
				t.Fatalf("the rows of one run have the action ids %s and %s", row.ActionID, h.rec.entries[0].ActionID)
			}
			if len(h.rec.entries[i].Targets) != 0 || len(h.rec.entries[i].Scopes) != 2 {
				t.Fatalf("entry %d = %+v", i, h.rec.entries[i])
			}
		}
	})
	t.Run("a failed pair is undone and the others stay", func(t *testing.T) {
		h := tdb.harness(t)
		pairs := []endsPair{newPair(), newPair(), newPair()}
		res, err := relationBulkRun(ctxOf(rbac.Superadmin), h, pairs, pairs[1])
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []endsPair{pairs[0], pairs[2]}) || len(res.Failed) != 1 || res.Failed[0].ID != pairs[1] || !errors.Is(res.Failed[0].Err, ErrBody) {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h, pairStrings(pairs[0], pairs[2])...)
		wantResults(t, h, audit.Succeeded, audit.Failed, audit.Succeeded)
	})
	t.Run("a pair with one denied end is a refusal and the others run", func(t *testing.T) {
		h := tdb.harness(t)
		pairs := []endsPair{newPair(), newPair(), newPair()}
		for _, i := range []int{0, 2} {
			h.grants.owned[pairs[i].from.Runtime()] = rbac.PermissionUpdate
			h.grants.owned[pairs[i].to.Runtime()] = rbac.PermissionUpdate
		}
		h.grants.owned[pairs[1].from.Runtime()] = rbac.PermissionUpdate
		res, err := relationBulkRun(ctxOf(rbac.User), h, pairs)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []endsPair{pairs[0], pairs[2]}) || len(res.Failed) != 1 || res.Failed[0].ID != pairs[1] {
			t.Fatalf("got %+v", res)
		}
		wantCode(t, res.Failed[0].Err, "domain_update_forbidden")
		wantWrites(t, h, pairStrings(pairs[0], pairs[2])...)
		wantResults(t, h, audit.Succeeded, audit.Refused, audit.Succeeded)
		wantLogCount(t, h, 3)
	})
	t.Run("a pair named twice is an input error with no entry and no write", func(t *testing.T) {
		h := tdb.harness(t)
		p := newPair()
		_, err := relationBulkRun(ctxOf(rbac.Superadmin), h, []endsPair{p, newPair(), p})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("no pair is an empty result with no entry", func(t *testing.T) {
		h := tdb.harness(t)
		res, err := relationBulkRun(ctxOf(rbac.Superadmin), h, nil)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantLogCount(t, h, 0)
	})
}

func TestBulkItemEndsFitTheKind(t *testing.T) {
	tdb := newTestDB(t)
	run := func(h *harness, kind rbac.BulkKind, ends []entity.RuntimeID) error {
		_, err := pipeline.WriteBulk(ctxOf(rbac.User), h.env, testBulk[entity.DomainID, entity.DomainID]{
			req:     bulkReq(kind),
			items:   []entity.DomainID{newID()},
			targets: func(entity.DomainID) []entity.RuntimeID { return ends },
			apply:   func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) { return id, nil },
		})
		return err
	}
	cases := []struct {
		name string
		kind rbac.BulkKind
		ends []entity.RuntimeID
	}{
		{"an entity item that names no entity", rbac.BulkEntities, nil},
		{"a relation item that names one end", rbac.BulkRelations, []entity.RuntimeID{newID().Runtime()}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := tdb.harness(t)
			wantCode(t, run(h, c.kind, c.ends), "domain_update_bad-request")
			wantWrites(t, h)
			wantLogCount(t, h, 0)
		})
	}
}
