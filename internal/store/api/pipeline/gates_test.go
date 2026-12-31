package pipeline_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func readOp() rbac.Operation {
	return rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead, ActionName: "read_domain", CodeOperation: errcode.Read}
}

func singleRead(id entity.DomainID) rbac.SingleRequirement {
	return rbac.SingleRequirement{Op: rbac.SingleOp{Operation: readOp()}, ID: id.Runtime()}
}

func globalRead() rbac.GlobalRequirement {
	return rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: readOp()}}
}

func superadminOnly() rbac.SuperadminRequirement {
	return rbac.SuperadminRequirement{Op: rbac.SuperadminOp{Operation: op()}}
}

func ok(context.Context, pgx.Tx) (string, error) { return "v", nil }

// refReader is a reader with references.
type refReader struct {
	testReader[string]
	refs []rbac.Requirement
}

func (r refReader) References() []rbac.Requirement { return r.refs }

// refWriter is a writer with references.
type refWriter struct {
	testWriter[string]
	refs []rbac.Requirement
}

func (w refWriter) References() []rbac.Requirement { return w.refs }

// ownerReader reads field rows named by id alone: owners is what the resolver finds.
type ownerReader struct {
	testReader[string]
	owners []entity.RuntimeID
	err    error
}

func (r ownerReader) FieldOwners(context.Context, pgx.Tx) ([]entity.RuntimeID, error) {
	return r.owners, r.err
}

// ownerWriter is the writer of field rows named by id alone.
type ownerWriter struct {
	testWriter[string]
	owners []entity.RuntimeID
}

func (w ownerWriter) FieldOwners(context.Context, pgx.Tx) ([]entity.RuntimeID, error) {
	return w.owners, nil
}

func fieldOwnerReq() rbac.FieldOwnerRequirement {
	return rbac.FieldOwnerRequirement{Op: rbac.SingleOp{Operation: op()}}
}

func missingRow() error { return errcode.NewEntity("domain", errcode.Update, errcode.NotFound) }

func TestAnyOfRequirement(t *testing.T) {
	tdb := newTestDB(t)
	read := func(h *harness, ctx context.Context, options ...rbac.Requirement) (string, error) {
		req := rbac.AnyOfRequirement{Op: readOp(), Options: options}
		return pipeline.Read(ctx, h.env, testReader[string]{req: req, body: ok})
	}
	t.Run("the target READ passes", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		h.grants.owned[id.Runtime()] = rbac.PermissionRead
		if got, err := read(h, ctxOf(rbac.User), singleRead(id), globalRead()); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("the global READ passes when the target READ is refused", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		h.grants.governed[h.global] = rbac.PermissionRead
		if got, err := read(h, ctxOf(rbac.User), singleRead(id), globalRead()); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("one of the candidates passes", func(t *testing.T) {
		h := tdb.harness(t)
		a, b, c := newID(), newID(), newID()
		h.grants.owned[c.Runtime()] = rbac.PermissionRead
		if got, err := read(h, ctxOf(rbac.User), singleRead(a), singleRead(b), singleRead(c)); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("every option refused is the refusal of the first", func(t *testing.T) {
		h := tdb.harness(t)
		called := false
		req := rbac.AnyOfRequirement{Op: readOp(), Options: []rbac.Requirement{singleRead(newID()), superadminOnly()}}
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: req, body: func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil }})
		wantCode(t, err, "domain_read_forbidden")
		if called {
			t.Fatal("the body ran after a refusal")
		}
	})
	t.Run("an error that is not a refusal stops at the option", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.failWith = ErrBody
		_, err := read(h, ctxOf(rbac.User), singleRead(newID()), globalRead())
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v, want the error of the decision", err)
		}
	})
	t.Run("a superadmin option passes the superadmin", func(t *testing.T) {
		h := tdb.harness(t)
		if _, err := read(h, ctxOf(rbac.Superadmin), superadminOnly()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no option is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.User))
		wantCode(t, err, "domain_read_bad-request")
	})
	t.Run("an option with no scope is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.User), rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: readOp()}})
		wantCode(t, err, "domain_read_bad-request")
	})
	t.Run("a field option is rejected", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.Superadmin), rbac.FieldRequirement{Owners: []rbac.SingleRequirement{singleRead(newID())}, Global: rbac.GlobalOp{Operation: readOp()}})
		if err == nil {
			t.Fatal("a field option ran")
		}
	})
	t.Run("a write is audited with the shape and targets of the option that passed", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		req := rbac.AnyOfRequirement{Op: op(), Options: []rbac.Requirement{singleReq(id), globalReq()}}
		h.grants.governed[h.global] = rbac.PermissionUpdate
		v := newV7String()
		if _, err := pipeline.Write(ctxOf(rbac.User), h.env, testWriter[string]{req: req, body: write(v, false)}); err != nil {
			t.Fatal(err)
		}
		wantWrites(t, h, v)
		wantResults(t, h, audit.Succeeded)
		if e := h.rec.entries[0]; e.Kind != audit.KindGlobal {
			t.Fatalf("kind = %s, want global", e.Kind)
		}
		wantTargets(t, h.rec.entries[0])
		h.grants.owned[id.Runtime()] = rbac.PermissionUpdate
		if _, err := pipeline.Write(ctxOf(rbac.User), h.env, testWriter[string]{req: req, body: write(newV7String(), false)}); err != nil {
			t.Fatal(err)
		}
		if e := h.rec.entries[1]; e.Kind != audit.KindSingleEntity {
			t.Fatalf("kind = %s, want single_entity", e.Kind)
		}
		wantTargets(t, h.rec.entries[1], id.Runtime())
	})
	t.Run("a write refused by every option leaves a refusal and no write", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		req := rbac.AnyOfRequirement{Op: op(), Options: []rbac.Requirement{singleReq(id), globalReq()}}
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, testWriter[string]{req: req, body: write("x", false)})
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		wantResults(t, h, audit.Refused)
		if e := h.rec.entries[0]; e.Kind != audit.KindSingleEntity {
			t.Fatalf("kind = %s, want the shape of the first option", e.Kind)
		}
		wantTargets(t, h.rec.entries[0], id.Runtime())
	})
}

// Rejected before the transaction, so it needs no database.
func TestAnyOfRequirementWithMonitorOption(t *testing.T) {
	req := rbac.AnyOfRequirement{Op: op(), Options: []rbac.Requirement{singleReq(newID()), monitorReq()}}
	called := false
	_, err := pipeline.Write(ctxOf(rbac.Monitor), pipeline.Env{}, testWriter[string]{req: req, body: func(context.Context, pgx.Tx) (string, error) {
		called = true
		return "", nil
	}})
	if err == nil || called {
		t.Fatalf("got %v, body called = %v, want a rejected requirement", err, called)
	}
}

func TestFieldRequirementWithNoGlobalRead(t *testing.T) {
	tdb := newTestDB(t)
	h, id := tdb.harness(t), newID()
	req := rbac.FieldRequirement{Owners: []rbac.SingleRequirement{singleRead(id)}}
	_, err := pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: req, body: ok})
	wantCode(t, err, "domain_read_bad-request")
	h.grants.owned[id.Runtime()] = rbac.PermissionRead
	if _, err := pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: req, body: ok}); err != nil {
		t.Fatal(err)
	}
}

func TestReferences(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("a read passes when the main requirement and every reference pass", func(t *testing.T) {
		h, main, ref := tdb.harness(t), newID(), newID()
		h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
		h.grants.owned[ref.Runtime()] = rbac.PermissionRead
		r := refReader{testReader: testReader[string]{req: singleReq(main), body: ok}, refs: []rbac.Requirement{singleRead(ref)}}
		if got, err := pipeline.Read(ctxOf(rbac.User), h.env, r); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("a refused reference refuses the read with its own error", func(t *testing.T) {
		h, main, ref := tdb.harness(t), newID(), newID()
		h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
		called := false
		r := refReader{
			testReader: testReader[string]{req: singleReq(main), body: func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil }},
			refs:       []rbac.Requirement{singleRead(ref)},
		}
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, r)
		wantCode(t, err, "domain_read_forbidden")
		if called {
			t.Fatal("the body ran after a refused reference")
		}
	})
	t.Run("a refused main requirement does not read the references", func(t *testing.T) {
		h := tdb.harness(t)
		r := refReader{testReader: testReader[string]{req: singleReq(newID()), body: ok}, refs: []rbac.Requirement{singleRead(newID())}}
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, r)
		wantCode(t, err, "domain_update_forbidden")
	})
	t.Run("the references of a write are audited as a refusal and leave no write", func(t *testing.T) {
		h, main, ref := tdb.harness(t), newID(), newID()
		h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
		w := refWriter{testWriter: testWriter[string]{req: singleReq(main), body: write("x", false)}, refs: []rbac.Requirement{singleRead(ref)}}
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, w)
		wantCode(t, err, "domain_read_forbidden")
		wantWrites(t, h)
		wantResults(t, h, audit.Refused)
		wantTargets(t, h.rec.entries[0], main.Runtime())
		h.grants.owned[ref.Runtime()] = rbac.PermissionRead
		v := newV7String()
		w.body = write(v, false)
		if _, err := pipeline.Write(ctxOf(rbac.User), h.env, w); err != nil {
			t.Fatal(err)
		}
		wantWrites(t, h, v)
		wantResults(t, h, audit.Refused, audit.Succeeded)
	})
	t.Run("an AnyOf reference that passes leaves the audit targets of the main requirement", func(t *testing.T) {
		h, main, ref := tdb.harness(t), newID(), newID()
		h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
		h.grants.owned[ref.Runtime()] = rbac.PermissionRead
		h.grants.governed[h.global] = rbac.PermissionFull()
		anyOf := rbac.AnyOfRequirement{Op: readOp(), Options: []rbac.Requirement{singleRead(newID()), globalRead()}}
		w := refWriter{testWriter: testWriter[string]{req: singleReq(main), body: write(newV7String(), false)}, refs: []rbac.Requirement{anyOf}}
		if _, err := pipeline.Write(ctxOf(rbac.User), h.env, w); err != nil {
			t.Fatal(err)
		}
		if e := h.rec.entries[0]; e.Kind != audit.KindSingleEntity {
			t.Fatalf("kind = %s, want single_entity of the main requirement", e.Kind)
		}
		wantTargets(t, h.rec.entries[0], main.Runtime())
	})
	t.Run("a superadmin reference admits a superadmin and no other role", func(t *testing.T) {
		for _, tc := range []struct {
			role    rbac.SystemRole
			wantErr bool
		}{{rbac.Superadmin, false}, {rbac.Monitor, true}, {rbac.User, true}} {
			role, wantErr := tc.role, tc.wantErr
			h, main := tdb.harness(t), newID()
			h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
			h.grants.governed[h.global] = rbac.PermissionFull()
			w := refWriter{testWriter: testWriter[string]{req: singleReq(main), body: write(newV7String(), false)}, refs: []rbac.Requirement{superadminOnly()}}
			_, err := pipeline.Write(ctxOf(role), h.env, w)
			if wantErr {
				wantCode(t, err, "domain_update_forbidden")
				wantResults(t, h, audit.Refused)
			} else if err != nil {
				t.Fatalf("role %d: %v", role, err)
			}
		}
	})
	t.Run("a superadmin requirement of a write leaves a detail in the entry", func(t *testing.T) {
		h := tdb.harness(t)
		if _, err := pipeline.Write(ctxOf(rbac.Superadmin), h.env, testWriter[string]{req: superadminOnly(), body: write(newV7String(), false)}); err != nil {
			t.Fatal(err)
		}
		if d := h.rec.entries[0].Description; d != "Success (superadmin only)" {
			t.Fatalf("description = %q", d)
		}
	})
	t.Run("no reference is the main requirement alone", func(t *testing.T) {
		h, main := tdb.harness(t), newID()
		h.grants.owned[main.Runtime()] = rbac.PermissionUpdate
		r := refReader{testReader: testReader[string]{req: singleReq(main), body: ok}}
		if _, err := pipeline.Read(ctxOf(rbac.User), h.env, r); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a field reference is rejected before the transaction", func(t *testing.T) {
		h := tdb.harness(t)
		field := rbac.FieldRequirement{Owners: []rbac.SingleRequirement{singleRead(newID())}, Global: rbac.GlobalOp{Operation: readOp()}}
		r := refReader{testReader: testReader[string]{req: globalReq(), body: ok}, refs: []rbac.Requirement{field}}
		if _, err := pipeline.Read(ctxOf(rbac.Superadmin), h.env, r); err == nil {
			t.Fatal("a field reference ran")
		}
	})
}

func TestFieldOwnerRequirement(t *testing.T) {
	tdb := newTestDB(t)
	read := func(h *harness, ctx context.Context, owners []entity.RuntimeID, err error) (string, error) {
		return pipeline.Read(ctx, h.env, ownerReader{testReader: testReader[string]{req: fieldOwnerReq(), body: ok}, owners: owners, err: err})
	}
	t.Run("an owner the user holds the bit on passes", func(t *testing.T) {
		h, owner := tdb.harness(t), newID()
		h.grants.owned[owner.Runtime()] = rbac.PermissionUpdate
		if got, err := read(h, ctxOf(rbac.User), []entity.RuntimeID{owner.Runtime()}, nil); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("every owner of several rows is needed", func(t *testing.T) {
		h, a, b := tdb.harness(t), newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		_, err := read(h, ctxOf(rbac.User), []entity.RuntimeID{a.Runtime(), b.Runtime()}, nil)
		wantCode(t, err, "domain_update_bad-request")
		h.grants.owned[b.Runtime()] = rbac.PermissionUpdate
		if _, err := read(h, ctxOf(rbac.User), []entity.RuntimeID{a.Runtime(), b.Runtime()}, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a refused owner and a row that does not exist are the same error", func(t *testing.T) {
		h, owner := tdb.harness(t), newID()
		called := false
		r := ownerReader{testReader: testReader[string]{req: fieldOwnerReq(), body: func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil }}}
		r.owners = []entity.RuntimeID{owner.Runtime()}
		_, refused := pipeline.Read(ctxOf(rbac.User), h.env, r)
		r.owners, r.err = nil, missingRow()
		_, missing := pipeline.Read(ctxOf(rbac.User), h.env, r)
		wantCode(t, refused, "domain_update_bad-request")
		wantCode(t, missing, "domain_update_bad-request")
		if refused.Error() != missing.Error() {
			t.Fatalf("the answers differ: %q and %q", refused, missing)
		}
		if called {
			t.Fatal("the body ran after a refusal")
		}
	})
	t.Run("a superadmin passes without a grant and gets the miss as it is", func(t *testing.T) {
		h, owner := tdb.harness(t), newID()
		if _, err := read(h, ctxOf(rbac.Superadmin), []entity.RuntimeID{owner.Runtime()}, nil); err != nil {
			t.Fatal(err)
		}
		_, err := read(h, ctxOf(rbac.Superadmin), nil, missingRow())
		wantCode(t, err, "domain_update_not-found")
	})
	t.Run("an error of the resolver that is not a miss is returned as it is", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.User), nil, ErrBody)
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no row named is invalid input", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.User), nil, nil)
		wantCode(t, err, "domain_update_bad-request")
	})
	t.Run("a reader that does not resolve owners is an error", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := pipeline.Read(ctxOf(rbac.Superadmin), h.env, testReader[string]{req: fieldOwnerReq(), body: ok})
		if err == nil {
			t.Fatal("a requirement with no resolver ran")
		}
	})
	t.Run("a write names the owners in its entry", func(t *testing.T) {
		h, owner := tdb.harness(t), newID()
		h.grants.owned[owner.Runtime()] = rbac.PermissionUpdate
		w := ownerWriter{testWriter: testWriter[string]{req: fieldOwnerReq(), body: write("w", false)}, owners: []entity.RuntimeID{owner.Runtime()}}
		if _, err := pipeline.Write(ctxOf(rbac.User), h.env, w); err != nil {
			t.Fatal(err)
		}
		wantWrites(t, h, "w")
		wantResults(t, h, audit.Succeeded)
		wantTargets(t, h.rec.entries[0], owner.Runtime())
	})
	t.Run("a refused write is a refusal entry and no write", func(t *testing.T) {
		h, owner := tdb.harness(t), newID()
		w := ownerWriter{testWriter: testWriter[string]{req: fieldOwnerReq(), body: write("w", false)}, owners: []entity.RuntimeID{owner.Runtime()}}
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, w)
		wantCode(t, err, "domain_update_bad-request")
		wantWrites(t, h)
		wantResults(t, h, audit.Refused)
		wantTargets(t, h.rec.entries[0], owner.Runtime())
	})
	t.Run("a caller that may read every refused owner is forbidden", func(t *testing.T) {
		h, a, b := tdb.harness(t), newID(), newID()
		req := fieldOwnerReq()
		req.Read = rbac.SingleOp{Operation: readOp()}
		w := ownerWriter{testWriter: testWriter[string]{req: req, body: write("w", false)}, owners: []entity.RuntimeID{a.Runtime(), b.Runtime()}}
		h.grants.owned[a.Runtime()] = rbac.PermissionRead
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, w)
		wantCode(t, err, "domain_update_bad-request")
		h.grants.owned[b.Runtime()] = rbac.PermissionRead
		_, err = pipeline.Write(ctxOf(rbac.User), h.env, w)
		wantCode(t, err, "domain_update_forbidden")
		wantWrites(t, h)
		wantResults(t, h, audit.Refused, audit.Refused)
	})
	t.Run("a missing row of a write is a failure entry", func(t *testing.T) {
		h := tdb.harness(t)
		w := missingOwnerWriter{testWriter: testWriter[string]{req: fieldOwnerReq(), body: write("w", false)}}
		_, err := pipeline.Write(ctxOf(rbac.User), h.env, w)
		wantCode(t, err, "domain_update_bad-request")
		wantResults(t, h, audit.Failed)
	})
}

func candidatesReq() rbac.FieldOwnerCandidatesRequirement {
	return rbac.FieldOwnerCandidatesRequirement{Op: rbac.SingleOp{Operation: readOp()}, Global: rbac.GlobalOp{Operation: readOp()}}
}

func missingRead() error { return errcode.NewEntity("domain", errcode.Read, errcode.NotFound) }

func TestFieldOwnerCandidatesRequirement(t *testing.T) {
	tdb := newTestDB(t)
	read := func(h *harness, ctx context.Context, candidates []entity.RuntimeID, err error) (string, error) {
		return pipeline.Read(ctx, h.env, ownerReader{testReader: testReader[string]{req: candidatesReq(), body: ok}, owners: candidates, err: err})
	}
	t.Run("the bit on one of several candidates passes", func(t *testing.T) {
		h, a, b, c := tdb.harness(t), newID(), newID(), newID()
		h.grants.owned[b.Runtime()] = rbac.PermissionRead
		if got, err := read(h, ctxOf(rbac.User), []entity.RuntimeID{a.Runtime(), b.Runtime(), c.Runtime()}, nil); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("no candidate with the bit is refused as invalid input", func(t *testing.T) {
		h, a, b := tdb.harness(t), newID(), newID()
		called := false
		r := ownerReader{testReader: testReader[string]{req: candidatesReq(), body: func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil }}}
		r.owners = []entity.RuntimeID{a.Runtime(), b.Runtime()}
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, r)
		wantCode(t, err, "domain_read_bad-request")
		if called {
			t.Fatal("the body ran after a refusal")
		}
	})
	t.Run("the global READ alone passes", func(t *testing.T) {
		h, a := tdb.harness(t), newID()
		h.grants.governed[h.global] = rbac.PermissionRead
		if got, err := read(h, ctxOf(rbac.User), []entity.RuntimeID{a.Runtime()}, nil); err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("a row with no candidate passes through the global READ only", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := read(h, ctxOf(rbac.User), nil, nil)
		wantCode(t, err, "domain_read_bad-request")
		h.grants.governed[h.global] = rbac.PermissionRead
		if _, err := read(h, ctxOf(rbac.User), nil, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a refusal and a missing row are the same error", func(t *testing.T) {
		h, a := tdb.harness(t), newID()
		_, refused := read(h, ctxOf(rbac.User), []entity.RuntimeID{a.Runtime()}, nil)
		_, missing := read(h, ctxOf(rbac.User), nil, missingRead())
		wantCode(t, refused, "domain_read_bad-request")
		wantCode(t, missing, "domain_read_bad-request")
		if refused.Error() != missing.Error() {
			t.Fatalf("the answers differ: %q and %q", refused, missing)
		}
	})
	t.Run("a caller that passes the global READ gets the miss as it is", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.governed[h.global] = rbac.PermissionRead
		_, err := read(h, ctxOf(rbac.User), nil, missingRead())
		wantCode(t, err, "domain_read_not-found")
		_, err = read(h, ctxOf(rbac.Superadmin), nil, missingRead())
		wantCode(t, err, "domain_read_not-found")
	})
	t.Run("a superadmin and a monitor pass without a grant", func(t *testing.T) {
		h, a := tdb.harness(t), newID()
		for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
			if _, err := read(h, ctxOf(role), []entity.RuntimeID{a.Runtime()}, nil); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("an error of the resolver that is not a miss is returned as it is", func(t *testing.T) {
		h := tdb.harness(t)
		h.grants.governed[h.global] = rbac.PermissionRead
		_, err := read(h, ctxOf(rbac.User), nil, ErrBody)
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a reader that does not resolve candidates is an error", func(t *testing.T) {
		h := tdb.harness(t)
		_, err := pipeline.Read(ctxOf(rbac.Superadmin), h.env, testReader[string]{req: candidatesReq(), body: ok})
		if err == nil {
			t.Fatal("a requirement with no resolver ran")
		}
	})
	t.Run("it is not an option of an any-of requirement", func(t *testing.T) {
		h := tdb.harness(t)
		req := rbac.AnyOfRequirement{Op: readOp(), Options: []rbac.Requirement{candidatesReq()}}
		if _, err := pipeline.Read(ctxOf(rbac.Superadmin), h.env, testReader[string]{req: req, body: ok}); err == nil {
			t.Fatal("a field requirement ran as an option")
		}
	})
}

type missingOwnerWriter struct{ testWriter[string] }

func (missingOwnerWriter) FieldOwners(context.Context, pgx.Tx) ([]entity.RuntimeID, error) {
	return nil, missingRow()
}

// ownerBulk is a bulk of field rows named by id alone. Targets is not set: a bulk of field
// owners must not call it.
type ownerBulk struct {
	testBulk[string, string]
	owners map[string]entity.RuntimeID
}

func (b ownerBulk) FieldOwners(_ context.Context, _ pgx.Tx, items []string) ([]entity.RuntimeID, error) {
	out := make([]entity.RuntimeID, len(items))
	for i, item := range items {
		out[i] = b.owners[item]
	}
	return out, nil
}

func newOwnerBulk(items []string, owners map[string]entity.RuntimeID) ownerBulk {
	return ownerBulk{
		testBulk: testBulk[string, string]{
			req:   bulkReq(rbac.BulkFieldOwners),
			items: items,
			apply: func(ctx context.Context, tx pgx.Tx, item string) (string, error) {
				if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, item); err != nil {
					return "", err
				}
				return item, nil
			},
		},
		owners: owners,
	}
}

func TestBulkFieldOwners(t *testing.T) {
	tdb := newTestDB(t)
	// setup grants the user the bit on the owner of "a" only; "gone" has no owner.
	setup := func(h *harness) (ownerBulk, entity.DomainID) {
		a, b := newID(), newID()
		h.grants.owned[a.Runtime()] = rbac.PermissionUpdate
		return newOwnerBulk([]string{"a", "b", "gone"}, map[string]entity.RuntimeID{"a": a.Runtime(), "b": b.Runtime()}), a
	}
	t.Run("a write fails the refused and the missing items alone", func(t *testing.T) {
		h := tdb.harness(t)
		bulk, a := setup(h)
		res, err := pipeline.WriteBulk(ctxOf(rbac.User), h.env, bulk)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []string{"a"}) || len(res.Failed) != 2 || res.Failed[0].ID != "b" || res.Failed[1].ID != "gone" {
			t.Fatalf("got %+v", res)
		}
		wantCode(t, res.Failed[0].Err, "domain_update_forbidden")
		wantCode(t, res.Failed[1].Err, "domain_update_forbidden")
		wantWrites(t, h, "a")
		wantResults(t, h, audit.Succeeded, audit.Refused, audit.Refused)
		wantTargets(t, h.rec.entries[0], a.Runtime())
		if len(h.rec.entries[2].Targets) != 0 {
			t.Fatalf("the entry of a missing row names %v", h.rec.entries[2].Targets)
		}
	})
	t.Run("a superadmin runs every body and gets the miss from it", func(t *testing.T) {
		h := tdb.harness(t)
		bulk, _ := setup(h)
		res, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, bulk)
		if err != nil || len(res.Successes) != 3 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
	t.Run("a read fails the refused and the missing items alone", func(t *testing.T) {
		h := tdb.harness(t)
		bulk, _ := setup(h)
		bulk.apply = func(_ context.Context, _ pgx.Tx, item string) (string, error) { return item, nil }
		res, err := pipeline.ReadBulk(ctxOf(rbac.User), h.env, ownerBulkReader{bulk})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Successes, []string{"a"}) || len(res.Failed) != 2 {
			t.Fatalf("got %+v", res)
		}
		wantCode(t, res.Failed[1].Err, "domain_update_forbidden")
	})
	t.Run("a missing row is denied before the gate even when the reader would grant it", func(t *testing.T) {
		h := tdb.harness(t)
		bulk, _ := setup(h)
		h.grants.owned[entity.RuntimeID{}] = rbac.PermissionFull()
		res, err := pipeline.WriteBulk(ctxOf(rbac.User), h.env, bulk)
		if err != nil || !slices.Equal(res.Successes, []string{"a"}) || len(res.Failed) != 2 || res.Failed[1].ID != "gone" {
			t.Fatalf("got %+v, %v", res, err)
		}
		wantWrites(t, h, "a")
	})
	t.Run("a bulk with no resolver is an error", func(t *testing.T) {
		h := tdb.harness(t)
		plain := testBulk[string, string]{req: bulkReq(rbac.BulkFieldOwners), items: []string{"a"}, apply: func(context.Context, pgx.Tx, string) (string, error) { return "", nil }}
		if _, err := pipeline.WriteBulk(ctxOf(rbac.Superadmin), h.env, plain); err == nil {
			t.Fatal("a bulk with no resolver ran")
		}
	})
}

// ownerBulkReader makes an ownerBulk a BulkReader as well.
type ownerBulkReader struct{ ownerBulk }

// detailedBulk is a bulk write with a detail for the run and for each item.
type detailedBulk struct {
	testBulk[entity.DomainID, entity.DomainID]
	run string
}

func (b detailedBulk) AuditDetail() string                       { return b.run }
func (b detailedBulk) AuditItemDetail(id entity.DomainID) string { return "item " + id.String() }

func TestBulkAuditDetail(t *testing.T) {
	tdb := newTestDB(t)
	for name, run := range map[string]string{"run and item": "kind/name", "item only": ""} {
		t.Run(name, func(t *testing.T) {
			h := tdb.harness(t)
			ids := []entity.DomainID{newID(), newID(), newID()}
			h.grants.owned[ids[0].Runtime()] = rbac.PermissionUpdate
			h.grants.owned[ids[2].Runtime()] = rbac.PermissionUpdate
			bulk := detailedBulk{run: run, testBulk: testBulk[entity.DomainID, entity.DomainID]{
				req:     bulkReq(rbac.BulkEntities),
				items:   ids,
				targets: domainTargets,
				apply: func(_ context.Context, _ pgx.Tx, id entity.DomainID) (entity.DomainID, error) {
					if id == ids[2] {
						return id, ErrBody
					}
					return id, nil
				},
			}}
			if _, err := pipeline.WriteBulk(ctxOf(rbac.User), h.env, bulk); err != nil {
				t.Fatal(err)
			}
			wantResults(t, h, audit.Succeeded, audit.Refused, audit.Failed)
			for i, id := range ids {
				want := "(item " + id.String() + ")"
				if run != "" {
					want = "(" + run + ", item " + id.String() + ")"
				}
				if d := h.rec.entries[i].Description; !strings.HasSuffix(d, want) {
					t.Fatalf("entry %d description = %q, want it to end with %q", i, d, want)
				}
			}
			if d := h.rec.entries[0].Description; !strings.HasPrefix(d, "Success (") {
				t.Fatalf("description of a success = %q", d)
			}
		})
	}
	t.Run("a bulk with no detail keeps the plain description", func(t *testing.T) {
		h := tdb.harness(t)
		ids := []entity.DomainID{newID()}
		if _, err := bulkRun(ctxOf(rbac.Superadmin), h, ids); err != nil {
			t.Fatal(err)
		}
		if d := h.rec.entries[0].Description; d != "Success" {
			t.Fatalf("description = %q", d)
		}
	})
}

// publicProbe is a PublicReader of the rows of scoped_probe in the scope it is given.
type publicProbe struct {
	op   rbac.Operation
	read func(ctx context.Context, tx pgx.Tx, public pipeline.Public) ([]string, error)
}

func (p publicProbe) Operation() rbac.Operation { return p.op }

func (publicProbe) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (p publicProbe) Read(ctx context.Context, tx pgx.Tx, public pipeline.Public) ([]string, error) {
	return p.read(ctx, tx, public)
}

func TestReadPublic(t *testing.T) {
	tdb := newTestDB(t)
	type world struct {
		h      *harness
		public entity.RuntimeID
		env    pipeline.Env
	}
	setup := func(t *testing.T) world {
		h := tdb.harness(t)
		if _, err := h.pool.Exec(t.Context(), `CREATE TABLE scoped_probe (scope uuid NOT NULL, v text NOT NULL)`); err != nil {
			t.Fatal(err)
		}
		public := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
		other := uuid.Must(uuid.NewV7())
		for _, row := range []struct {
			scope uuid.UUID
			v     string
		}{{public.UUID, "open-1"}, {other, "domain-1"}, {public.UUID, "open-2"}, {other, "domain-2"}} {
			if _, err := h.pool.Exec(t.Context(), `INSERT INTO scoped_probe (scope, v) VALUES ($1, $2)`, row.scope, row.v); err != nil {
				t.Fatal(err)
			}
		}
		env := h.env
		env.Gate = rbacstore.NewGate(h.grants, rbacstore.Singletons{Global: h.global, Public: public})
		return world{h: h, public: public, env: env}
	}
	reader := publicProbe{
		op: readOp(),
		read: func(ctx context.Context, tx pgx.Tx, public pipeline.Public) ([]string, error) {
			rows, err := tx.Query(ctx, `SELECT v FROM scoped_probe WHERE scope = $1 ORDER BY v`, public.Scope.UUID)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[string])
		},
	}
	t.Run("a caller with no identity reads the rows of the public scope only", func(t *testing.T) {
		w := setup(t)
		h, env := w.h, w.env
		got, err := pipeline.ReadPublic(context.Background(), env, reader)
		if err != nil || !slices.Equal(got, []string{"open-1", "open-2"}) {
			t.Fatalf("got %v, %v", got, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("the scope the reader gets is the public singleton", func(t *testing.T) {
		w := setup(t)
		public, env := w.public, w.env
		var seen entity.RuntimeID
		_, err := pipeline.ReadPublic(context.Background(), env, publicProbe{op: readOp(), read: func(_ context.Context, _ pgx.Tx, p pipeline.Public) ([]string, error) {
			seen = p.Scope
			return nil, nil
		}})
		if err != nil || seen != public {
			t.Fatalf("scope = %v, want %v, err %v", seen, public, err)
		}
	})
	t.Run("a request with an actor reads the same rows", func(t *testing.T) {
		env := setup(t).env
		got, err := pipeline.ReadPublic(ctxOf(rbac.User), env, reader)
		if err != nil || !slices.Equal(got, []string{"open-1", "open-2"}) {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("the transaction is read only", func(t *testing.T) {
		env := setup(t).env
		_, err := pipeline.ReadPublic(context.Background(), env, publicProbe{op: readOp(), read: func(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]string, error) {
			_, err := tx.Exec(ctx, `INSERT INTO scoped_probe (scope, v) VALUES ($1, 'x')`, uuid.Must(uuid.NewV7()))
			return nil, err
		}})
		if err == nil {
			t.Fatal("a public read wrote")
		}
	})
	t.Run("an error of the body is returned", func(t *testing.T) {
		env := setup(t).env
		_, err := pipeline.ReadPublic(context.Background(), env, publicProbe{op: readOp(), read: func(context.Context, pgx.Tx, pipeline.Public) ([]string, error) {
			return nil, ErrBody
		}})
		if !errors.Is(err, ErrBody) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("only a READ is public", func(t *testing.T) {
		env := setup(t).env
		called := false
		_, err := pipeline.ReadPublic(context.Background(), env, publicProbe{op: op(), read: func(context.Context, pgx.Tx, pipeline.Public) ([]string, error) {
			called = true
			return nil, nil
		}})
		if err == nil || called {
			t.Fatalf("an update was read as public: err %v, called %v", err, called)
		}
	})
}

// A read whose requirement is a write permission is the gate of an operation whose work runs
// after the read returns, such as the send of a test message: it records nothing, and a user
// without the bit is refused before the work.
func TestReadGateOfAnExternalCall(t *testing.T) {
	tdb := newTestDB(t)
	t.Run("the holder of the write bit gets the data to call with", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		h.grants.owned[id.Runtime()] = rbac.PermissionUpdate
		got, err := pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: singleReq(id), body: ok})
		if err != nil || got != "v" {
			t.Fatalf("got %q, %v", got, err)
		}
		wantLogCount(t, h, 0)
	})
	t.Run("a user with the READ bit only is refused", func(t *testing.T) {
		h, id := tdb.harness(t), newID()
		h.grants.owned[id.Runtime()] = rbac.PermissionRead
		called := false
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, testReader[string]{req: singleReq(id), body: func(context.Context, pgx.Tx) (string, error) { called = true; return "", nil }})
		wantCode(t, err, "domain_update_forbidden")
		if called {
			t.Fatal("the body ran after a refusal")
		}
		wantLogCount(t, h, 0)
	})
	t.Run("the references of the call are read in the same transaction", func(t *testing.T) {
		h, rule, channel := tdb.harness(t), newID(), newID()
		h.grants.owned[rule.Runtime()] = rbac.PermissionUpdate
		r := refReader{testReader: testReader[string]{req: singleReq(rule), body: ok}, refs: []rbac.Requirement{singleRead(channel)}}
		_, err := pipeline.Read(ctxOf(rbac.User), h.env, r)
		wantCode(t, err, "domain_read_forbidden")
		h.grants.owned[channel.Runtime()] = rbac.PermissionRead
		if _, err := pipeline.Read(ctxOf(rbac.User), h.env, r); err != nil {
			t.Fatal(err)
		}
	})
}

const (
	publicRows     schema.Table          = "public_rows"
	colPublicID    schema.Col[uuid.UUID] = "public_rows.id"
	colPublicAt    schema.Col[time.Time] = "public_rows.created_at"
	colPublicScope schema.Col[uuid.UUID] = "public_rows.scope"
	colPublicName  schema.Col[string]    = "public_rows.v"
)

type publicRow struct{ V string }

type publicRowScanner struct{}

func (publicRowScanner) Scan(r search.Row) (publicRow, error) {
	var row publicRow
	return row, r.Scan(&row.V)
}

// PublicSearch reads the rows of the public scope whatever the query holds.
func TestPublicSearch(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	if _, err := h.pool.Exec(ctx, `CREATE TABLE public_rows (id uuid PRIMARY KEY, scope uuid NOT NULL, v text NOT NULL, created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	public := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	other := uuid.Must(uuid.NewV7())
	for _, row := range []struct {
		scope uuid.UUID
		v     string
	}{{public.UUID, "open"}, {other, "domain"}} {
		if _, err := h.pool.Exec(ctx, `INSERT INTO public_rows (id, scope, v) VALUES ($1, $2, $3)`, uuid.Must(uuid.NewV7()), row.scope, row.v); err != nil {
			t.Fatal(err)
		}
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table: publicRows, Entity: "domain", ID: colPublicID, CreatedAt: colPublicAt,
		Scopes: map[entity.Type]schema.AnyCol{rbacstore.GlobalType: colPublicScope},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := h.env
	env.Gate = rbacstore.NewGate(h.grants, rbacstore.Singletons{Global: h.global, Public: public})
	res, err := pipeline.ReadPublicSearch(context.Background(), env, pipeline.PublicSearch[publicRow]{
		Searcher: search.New(spec, publicRowScanner{}),
		Op:       readOp(),
		Query:    search.Query{Columns: []schema.AnyCol{colPublicName}},
	})
	if err != nil || len(res.Items) != 1 || res.Items[0].V != "open" {
		t.Fatalf("got %+v, %v", res, err)
	}
}
