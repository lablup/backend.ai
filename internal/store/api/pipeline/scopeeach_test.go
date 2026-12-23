package pipeline_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The test parents are domains and the children are of another entity type, so a decision is
// the READ of the child type in the scope of the parent.
const childType entity.Type = "container_registry"

// childList is the answer of the test read: the children under one parent and their count.
type childList struct {
	parent entity.DomainID
	items  []string
	total  int
}

// childrenUnder reads the children under each scope of the grant, as a body that makes its
// condition from Granted.Scopes only. It records the scopes it was given.
type childrenUnder struct {
	parents []entity.DomainID
	seen    *[]entity.RuntimeID
}

func (childrenUnder) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: childType, Permission: rbac.PermissionRead, ActionName: "list_children", CodeOperation: errcode.Search,
	}}}
}

func (childrenUnder) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r childrenUnder) Parents() []entity.DomainID { return r.parents }

func (childrenUnder) Empty(parent entity.DomainID) childList {
	return childList{parent: parent, items: []string{}}
}

func (r childrenUnder) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]childList, error) {
	*r.seen = slices.Clone(g.Scopes)
	out := make([]childList, len(g.Scopes))
	for i, s := range g.Scopes {
		rows, err := tx.Query(ctx, `SELECT substr(v, 38) FROM probe WHERE v LIKE $1 ORDER BY v`, s.UUID.String()+"/%")
		if err != nil {
			return nil, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		id, err := entity.As[entity.DomainKind](s)
		if err != nil {
			return nil, err
		}
		out[i] = childList{parent: id, items: items, total: len(items)}
	}
	return out, nil
}

// child adds a child under the parent.
func (h *harness) child(t *testing.T, parent entity.DomainID, name string) {
	t.Helper()
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO probe (v) VALUES ($1)`, parent.String()+"/"+name); err != nil {
		t.Fatal(err)
	}
}

// allow gives the bit to the scope for the entity type.
func (h *harness) allow(typ entity.Type, scope entity.DomainID, bit rbac.Permission) {
	if h.grants.governedBy == nil {
		h.grants.governedBy = map[entity.Type]map[entity.RuntimeID]rbac.Permission{}
	}
	if h.grants.governedBy[typ] == nil {
		h.grants.governedBy[typ] = map[entity.RuntimeID]rbac.Permission{}
	}
	h.grants.governedBy[typ][scope.Runtime()] = bit
}

func TestReadScopeEach(t *testing.T) {
	tdb := newTestDB(t)
	type outcome struct {
		lists []childList
		seen  []entity.RuntimeID
		err   error
	}
	run := func(h *harness, ctx context.Context, parents ...entity.DomainID) outcome {
		var o outcome
		o.lists, o.err = pipeline.ReadScopeEach(ctx, h.env, childrenUnder{parents: parents, seen: &o.seen})
		return o
	}
	want := func(t *testing.T, got []childList, want ...childList) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		for i := range got {
			if got[i].parent != want[i].parent || !slices.Equal(got[i].items, want[i].items) || got[i].total != want[i].total {
				t.Fatalf("list %d = %+v, want %+v", i, got[i], want[i])
			}
		}
	}
	type fixture struct {
		h    *harness
		a, b entity.DomainID
	}
	setup := func(t *testing.T) fixture {
		f := fixture{h: tdb.harness(t), a: newID(), b: newID()}
		f.h.child(t, f.a, "a1")
		f.h.child(t, f.a, "a2")
		f.h.child(t, f.b, "b1")
		return f
	}

	t.Run("a user allowed in one parent reads its list and gets an empty list of the other", func(t *testing.T) {
		f := setup(t)
		h, a, b := f.h, f.a, f.b
		h.allow(childType, a, rbac.PermissionRead)
		o := run(h, ctxOf(rbac.User), a, b)
		got, seen, err := o.lists, o.seen, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{"a1", "a2"}, 2}, childList{b, []string{}, 0})
		if !slices.Equal(seen, []entity.RuntimeID{a.Runtime()}) {
			t.Fatalf("the body was given %v, want only the allowed parent", seen)
		}
		wantLogCount(t, h, 0)
		wantResults(t, h)
	})
	t.Run("the order of the parents is the order of the lists", func(t *testing.T) {
		f := setup(t)
		h, a, b := f.h, f.a, f.b
		h.allow(childType, b, rbac.PermissionRead)
		o := run(h, ctxOf(rbac.User), b, a)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{b, []string{"b1"}, 1}, childList{a, []string{}, 0})
	})
	t.Run("every parent denied is empty lists and the body does not run", func(t *testing.T) {
		f := setup(t)
		h, a, b := f.h, f.a, f.b
		o := run(h, ctxOf(rbac.User), a, b)
		got, seen, err := o.lists, o.seen, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{}, 0}, childList{b, []string{}, 0})
		if seen != nil {
			t.Fatalf("the body ran for %v", seen)
		}
	})
	t.Run("a bit below the operation is a denial", func(t *testing.T) {
		f := setup(t)
		h, a := f.h, f.a
		h.allow(childType, a, rbac.PermissionUpdate)
		o := run(h, ctxOf(rbac.User), a)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{}, 0})
	})
	t.Run("the READ of the parent type alone does not read the children", func(t *testing.T) {
		f := setup(t)
		f.h.allow("domain", f.a, rbac.PermissionRead)
		o := run(f.h, ctxOf(rbac.User), f.a)
		if o.err != nil {
			t.Fatal(o.err)
		}
		want(t, o.lists, childList{f.a, []string{}, 0})
		if o.seen != nil {
			t.Fatalf("the body ran for %v", o.seen)
		}
	})
	t.Run("the gate asks for the entity type of the children", func(t *testing.T) {
		f := setup(t)
		f.h.allow(childType, f.a, rbac.PermissionRead)
		if o := run(f.h, ctxOf(rbac.User), f.a, f.b); o.err != nil {
			t.Fatal(o.err)
		}
		if !slices.Equal(f.h.grants.governedTypes, []entity.Type{childType}) {
			t.Fatalf("the gate asked for %v, want one read of %s", f.h.grants.governedTypes, childType)
		}
	})
	t.Run("the permission is the governance of the scope, not the ownership of the parent", func(t *testing.T) {
		f := setup(t)
		h, a := f.h, f.a
		h.grants.owned[a.Runtime()] = rbac.PermissionRead
		o := run(h, ctxOf(rbac.User), a)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{}, 0})
	})
	t.Run("a superadmin reads every parent, a parent with no node included", func(t *testing.T) {
		f := setup(t)
		h, a, b := f.h, f.a, f.b
		o := run(h, ctxOf(rbac.Superadmin), a, b)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{"a1", "a2"}, 2}, childList{b, []string{"b1"}, 1})
	})
	t.Run("a monitor reads every parent", func(t *testing.T) {
		f := setup(t)
		h, a, b := f.h, f.a, f.b
		o := run(h, ctxOf(rbac.Monitor), a, b)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got, childList{a, []string{"a1", "a2"}, 2}, childList{b, []string{"b1"}, 1})
	})
	t.Run("no parent is an empty answer", func(t *testing.T) {
		h := setup(t).h
		o := run(h, ctxOf(rbac.User))
		got, seen, err := o.lists, o.seen, o.err
		if err != nil || len(got) != 0 || seen != nil {
			t.Fatalf("got %+v, %v, %v", got, seen, err)
		}
	})
	t.Run("a parent named twice is invalid input", func(t *testing.T) {
		f := setup(t)
		h, a := f.h, f.a
		err := run(h, ctxOf(rbac.Superadmin), a, a).err
		wantCode(t, err, "container-registry_search_bad-request")
	})
	t.Run("no acting user is unauthorized", func(t *testing.T) {
		f := setup(t)
		h, a := f.h, f.a
		err := run(h, requestctx.WithRequestID(context.Background(), testRequestID), a).err
		wantCode(t, err, "container-registry_search_unauthorized")
	})
	t.Run("a failed decision is an error, not an empty list", func(t *testing.T) {
		f := setup(t)
		h, a := f.h, f.a
		h.grants.failWith = ErrBody
		err := run(h, ctxOf(rbac.User), a).err
		if err == nil {
			t.Fatal("got no error")
		}
	})
	t.Run("a parent that is denied does not stop the others, as the ids are not ordered", func(t *testing.T) {
		h := tdb.harness(t)
		parents := make([]entity.DomainID, 5)
		for i := range parents {
			parents[i] = entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
			h.child(t, parents[i], "k")
		}
		h.allow(childType, parents[1], rbac.PermissionRead)
		h.allow(childType, parents[3], rbac.PermissionRead)
		o := run(h, ctxOf(rbac.User), parents...)
		got, err := o.lists, o.err
		if err != nil {
			t.Fatal(err)
		}
		want(t, got,
			childList{parents[0], []string{}, 0}, childList{parents[1], []string{"k"}, 1}, childList{parents[2], []string{}, 0},
			childList{parents[3], []string{"k"}, 1}, childList{parents[4], []string{}, 0})
	})
}
