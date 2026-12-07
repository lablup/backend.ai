package operate_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/service/operate"
)

// bulkRun runs a Bulk of ids. The body writes the id and fails for the ids in failing.
func bulkRun(ctx context.Context, h *harness, ids []entity.DomainID, failing ...entity.DomainID) (query.Partial[entity.DomainID, entity.DomainID], error) {
	return operate.Bulk(ctx, h.env, operate.BulkCall[entity.DomainID, entity.DomainID]{
		Op:  rbac.BulkOp{Operation: op()},
		IDs: ids,
		Apply: func(ctx context.Context, tx pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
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

func idStrings(ids ...entity.DomainID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

func TestBulk(t *testing.T) {
	t.Run("success keeps the request order", func(t *testing.T) {
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
		res, err := bulkRun(ctxOf(rbac.Superadmin), h, nil)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("an id named twice is an input error with no entry and no write", func(t *testing.T) {
		h := newHarness(t)
		id := newID()
		_, err := bulkRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{id, newID(), id})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("no principal fails the whole call with no entry", func(t *testing.T) {
		h := newHarness(t)
		res, err := bulkRun(requestOnly(), h, []entity.DomainID{newID()})
		wantCode(t, err, "domain_update_unauthorized")
		if len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v", res)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("the decision fails: the whole call fails", func(t *testing.T) {
		h := newHarness(t)
		h.grants.failWith = ErrBody
		_, err := bulkRun(ctxOf(rbac.User), h, []entity.DomainID{newID()})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("audit write fails", func(t *testing.T) {
		h := newHarness(t)
		h.rec.failWith = ErrAudit
		_, err := bulkRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{newID()})
		if !errors.Is(err, ErrAudit) {
			t.Fatalf("got %v, want the audit error", err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
}

func atomicRun(ctx context.Context, h *harness, ids []entity.DomainID, body operate.Body[string]) (string, error) {
	return operate.AtomicBulk(ctx, h.env, operate.AtomicBulkCall[entity.DomainID, string]{Op: rbac.BulkOp{Operation: op()}, IDs: ids, Body: body})
}

func TestAtomicBulk(t *testing.T) {
	t.Run("every id gets a row of the same status and run", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		if _, err := atomicRun(ctxOf(rbac.Superadmin), h, ids, write("v", false)); err != nil {
			t.Fatal(err)
		}
		wantWrites(t, h, "v")
		wantResults(t, h, audit.Succeeded)
		wantTargets(t, h.rec.entries[0], ids[0].Runtime(), ids[1].Runtime(), ids[2].Runtime())
		for _, row := range wantLogCount(t, h, 3) {
			wantRow(t, row, "bulk", "success")
			if row.ActionID != h.rec.entries[0].ActionID {
				t.Fatalf("action id = %s", row.ActionID)
			}
		}
	})
	t.Run("one denied id refuses all and the body does not run", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID(), newID()}
		h.grants.owned[ids[0].Runtime()] = rbac.PermissionUpdate
		h.grants.owned[ids[2].Runtime()] = rbac.PermissionUpdate
		_, err := atomicRun(ctxOf(rbac.User), h, ids, write("v", false))
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		wantResults(t, h, audit.Refused)
		for _, row := range wantLogCount(t, h, 3) {
			wantRow(t, row, "bulk", "denied")
		}
	})
	t.Run("a body failure fails every id", func(t *testing.T) {
		h := newHarness(t)
		ids := []entity.DomainID{newID(), newID()}
		_, err := atomicRun(ctxOf(rbac.Superadmin), h, ids, write("v", true))
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
		wantWrites(t, h)
		for _, row := range wantLogCount(t, h, 2) {
			wantRow(t, row, "bulk", "error")
		}
	})
	t.Run("no id is an empty result with no entry and the body does not run", func(t *testing.T) {
		h := newHarness(t)
		got, err := atomicRun(ctxOf(rbac.Superadmin), h, nil, write("v", false))
		if err != nil || got != "" {
			t.Fatalf("got %q, %v", got, err)
		}
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("an id named twice is an input error with no entry", func(t *testing.T) {
		h := newHarness(t)
		id := newID()
		_, err := atomicRun(ctxOf(rbac.Superadmin), h, []entity.DomainID{id, id}, write("v", false))
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
}

// fieldBulk is a FieldBulk run: the owner of each row, the rows and the rows whose body fails.
type fieldBulk struct {
	owners  map[noteID]entity.RuntimeID
	ids     []noteID
	failing []noteID
}

func fieldBulkRun(ctx context.Context, h *harness, c fieldBulk) (query.Partial[noteID, noteID], error) {
	owners, ids, failing := c.owners, c.ids, c.failing
	return operate.FieldBulk(ctx, h.env, operate.FieldBulkCall[noteID, noteID]{
		Op:  rbac.BulkOp{Operation: op()},
		IDs: ids,
		Owners: func(context.Context, pgx.Tx, []noteID) (map[noteID]entity.RuntimeID, error) {
			return owners, nil
		},
		Missing: func(noteID) error {
			return errcode.NewField("domain", "note", errcode.Read, errcode.NotFound).Wrap(ErrMissing)
		},
		Apply: func(ctx context.Context, tx pgx.Tx, id noteID, _ entity.RuntimeID) (noteID, error) {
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

var ErrMissing = errors.New("the field row has no owner")

func TestFieldBulk(t *testing.T) {
	t.Run("a row with no owner fails without an entry, a denied owner is refused", func(t *testing.T) {
		h := newHarness(t)
		allowed, refused := newID(), newID()
		h.grants.owned[allowed.Runtime()] = rbac.PermissionRead | rbac.PermissionUpdate
		h.grants.owned[refused.Runtime()] = rbac.PermissionRead
		a, b, c, d := newNoteID(), newNoteID(), newNoteID(), newNoteID()
		owners := map[noteID]entity.RuntimeID{a: allowed.Runtime(), b: refused.Runtime(), c: allowed.Runtime()}
		res, err := fieldBulkRun(ctxOf(rbac.User), h, fieldBulk{owners: owners, ids: []noteID{a, b, c, d}})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []noteID{a, c}) || len(res.Failed) != 2 {
			t.Fatalf("got %+v", res)
		}
		wantCode(t, res.Failed[0].Err, "domain_update_forbidden")
		wantCode(t, res.Failed[1].Err, "domain_read_bad-request")
		if res.Failed[0].ID != b || res.Failed[1].ID != d {
			t.Fatalf("failures = %+v", res.Failed)
		}
		wantWrites(t, h, idStrings2(a, c)...)
		wantResults(t, h, audit.Succeeded, audit.Refused, audit.Succeeded)
		wantTargets(t, h.rec.entries[1], refused.Runtime())
		rows := wantLogCount(t, h, 3)
		for _, row := range rows {
			wantRow(t, row, "bulk", map[bool]string{true: "denied", false: "success"}[row.EntityID != nil && *row.EntityID == refused.UUID()])
			wantDescription(t, row, map[bool]string{true: "domain_update_forbidden", false: "Success"}[row.EntityID != nil && *row.EntityID == refused.UUID()])
		}
		if h.rec.entries[0].Description != "Success (domain_note:"+a.String()+")" {
			t.Fatalf("description = %q", h.rec.entries[0].Description)
		}
	})
	t.Run("a failed row is undone and the others stay", func(t *testing.T) {
		h := newHarness(t)
		owner := newID()
		a, b := newNoteID(), newNoteID()
		owners := map[noteID]entity.RuntimeID{a: owner.Runtime(), b: owner.Runtime()}
		res, err := fieldBulkRun(ctxOf(rbac.Superadmin), h, fieldBulk{owners: owners, ids: []noteID{a, b}, failing: []noteID{b}})
		if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, ErrBody) {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantWrites(t, h, a.String())
		wantResults(t, h, audit.Succeeded, audit.Failed)
	})
	t.Run("an unreadable owner and a missing row are the same failure with no entry", func(t *testing.T) {
		h := newHarness(t)
		hidden := newID()
		a, b := newNoteID(), newNoteID()
		res, err := fieldBulkRun(ctxOf(rbac.User), h, fieldBulk{owners: map[noteID]entity.RuntimeID{a: hidden.Runtime()}, ids: []noteID{a, b}})
		if err != nil || len(res.Failed) != 2 {
			t.Fatalf("got %+v, %v", res, err)
		}
		for _, f := range res.Failed {
			wantCode(t, f.Err, "domain_read_bad-request")
		}
		if res.Failed[0].Err.Error() != res.Failed[1].Err.Error() {
			t.Fatalf("the answers differ: %v and %v", res.Failed[0].Err, res.Failed[1].Err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("no owner at all is InvalidInput for a user and the missing error for a superadmin", func(t *testing.T) {
		h := newHarness(t)
		_, err := fieldBulkRun(ctxOf(rbac.User), h, fieldBulk{ids: []noteID{newNoteID()}})
		wantCode(t, err, "domain_read_bad-request")
		_, err = fieldBulkRun(ctxOf(rbac.Superadmin), h, fieldBulk{ids: []noteID{newNoteID()}})
		if !errors.Is(err, ErrMissing) {
			t.Fatalf("got %v", err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("no row is an empty result and a row named twice is an input error", func(t *testing.T) {
		h := newHarness(t)
		res, err := fieldBulkRun(ctxOf(rbac.Superadmin), h, fieldBulk{})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		a := newNoteID()
		_, err = fieldBulkRun(ctxOf(rbac.Superadmin), h, fieldBulk{ids: []noteID{a, a}})
		wantCode(t, err, "domain_update_bad-request")
		wantLogCount(t, h, 0)
	})
}

func idStrings2(ids ...noteID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return out
}

type endsPair struct{ from, to entity.DomainID }

func newPair() endsPair { return endsPair{from: newID(), to: newID()} }

// relationBulkRun runs a RelationBulk of pairs. The body writes the pair and fails for the
// pairs in failing.
func relationBulkRun(ctx context.Context, h *harness, pairs []endsPair, failing ...endsPair) (query.Partial[endsPair, endsPair], error) {
	return operate.RelationBulk(ctx, h.env, operate.RelationBulkCall[endsPair, endsPair]{
		Op:    rbac.BulkOp{Operation: op()},
		Items: pairs,
		Ends:  func(p endsPair) [2]entity.RuntimeID { return [2]entity.RuntimeID{p.from.Runtime(), p.to.Runtime()} },
		Apply: func(ctx context.Context, tx pgx.Tx, p endsPair) (endsPair, error) {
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
	t.Run("success keeps the request order and writes one relation row per pair with both ends as scopes", func(t *testing.T) {
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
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
		h := newHarness(t)
		p := newPair()
		_, err := relationBulkRun(ctxOf(rbac.Superadmin), h, []endsPair{p, newPair(), p})
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantLogCount(t, h, 0)
	})
	t.Run("no pair is an empty result with no entry", func(t *testing.T) {
		h := newHarness(t)
		res, err := relationBulkRun(ctxOf(rbac.Superadmin), h, nil)
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantLogCount(t, h, 0)
	})
}
