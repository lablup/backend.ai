package graph_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// The expected rows follow graph_write.V2GraphWriteOpsBase and share.write.V2ShareWriteOps
// on origin/main: _removed_from, transfer, add_membership, remove_membership, _govern,
// _ungovern, _widen_share, _narrow_share, _unshare, _unshare_if_empty.

func provisionAll(t *testing.T, pool *pgxpool.Pool, ids ...entity.RuntimeID) {
	t.Helper()
	mustTx(t, pool, func(tx pgx.Tx) error {
		for _, id := range ids {
			if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func projectID() entity.RuntimeID {
	return entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
}

func capBits(t *testing.T, pool *pgxpool.Pool, scope, member uuid.UUID) map[int16]bool {
	t.Helper()
	rows, err := pool.Query(t.Context(),
		`SELECT c.permission, c.all_fields FROM entity_membership_caps c JOIN entity_memberships m ON m.id = c.membership_id
		 WHERE m.virtual_entity_id = $1 AND m.member_entity_id = $2`, scope, member)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]any, error) {
		var bit int16
		var all bool
		err := r.Scan(&bit, &all)
		return [2]any{bit, all}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int16]bool{}
	for _, o := range out {
		got[o[0].(int16)] = o[1].(bool)
	}
	return got
}

func TestTransferMovesOwnAndGovernBetweenScopes(t *testing.T) {
	pool := newPool(t)
	from, to, project := domainID(), domainID(), projectID()
	provisionAll(t, pool, from, to)
	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{from})
	})

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().Transfer(t.Context(), tx, project, graph.Move{From: []entity.RuntimeID{from}, To: []entity.RuntimeID{to}})
	})

	p, f, d := nodeOf(t, pool, project), nodeOf(t, pool, from), nodeOf(t, pool, to)
	if _, ok := membership(t, pool, f, p); ok {
		t.Error("the old scope still owns the entity")
	}
	if binding(t, pool, p, f) {
		t.Error("the old scope still governs the entity")
	}
	if capped, ok := membership(t, pool, d, p); !ok || capped {
		t.Errorf("new scope own: found=%v capped=%v", ok, capped)
	}
	if !binding(t, pool, p, d) {
		t.Error("the new scope does not govern the entity")
	}
	if !binding(t, pool, p, p) {
		t.Error("the self govern went")
	}
}

func TestAddAndRemoveMembership(t *testing.T) {
	pool := newPool(t)
	a, b, p1, p2 := domainID(), domainID(), projectID(), projectID()
	provisionAll(t, pool, a, b, p1, p2)

	for range 2 {
		mustTx(t, pool, func(tx pgx.Tx) error {
			return graph.New().AddMembership(t.Context(), tx, []entity.RuntimeID{a, b}, []entity.RuntimeID{p1, p2})
		})
	}
	// 4 self owns + 4 scope owns, 4 self governs + 4 scope governs.
	if got := countOf(t, pool, "entity_memberships"); got != 8 {
		t.Errorf("entity_memberships = %d, want 8", got)
	}
	if got := countOf(t, pool, "scope_bindings"); got != 8 {
		t.Errorf("scope_bindings = %d, want 8", got)
	}

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().RemoveMembership(t.Context(), tx, []entity.RuntimeID{a}, []entity.RuntimeID{p1, p2})
	})
	if got := countOf(t, pool, "entity_memberships"); got != 6 {
		t.Errorf("entity_memberships = %d, want 6 after removing one scope", got)
	}
	if _, ok := membership(t, pool, nodeOf(t, pool, a), nodeOf(t, pool, p1)); ok {
		t.Error("scope a still owns p1")
	}
	if capped, ok := membership(t, pool, nodeOf(t, pool, b), nodeOf(t, pool, p1)); !ok || capped {
		t.Error("scope b lost p1")
	}
}

func TestGovernKeepsTheFirstCapAndUngovernRemovesIt(t *testing.T) {
	pool := newPool(t)
	scope, target := projectID(), domainID()
	provisionAll(t, pool, scope, target)
	s, g := nodeOf(t, pool, scope), nodeOf(t, pool, target)

	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: target}, rbac.PermissionRead); err != nil {
			return err
		}
		return graph.New().Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: target}, rbac.PermissionUpdate)
	})
	got := queryOne[int16](t, pool, `SELECT permission_cap FROM scope_bindings WHERE virtual_entity_id = $1 AND scope_entity_id = $2`, g, s)
	if got != 1 {
		t.Errorf("cap = %d, want READ kept", got)
	}

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().Ungovern(t.Context(), tx, graph.Link{Scope: scope, Entity: target})
	})
	if got := countOf(t, pool, "scope_bindings"); got != 2 {
		t.Errorf("scope_bindings = %d, want only the self governs", got)
	}
}

func TestWidenShareOpensShareAndAddsBits(t *testing.T) {
	pool := newPool(t)
	scope, project := domainID(), projectID()
	provisionAll(t, pool, scope, project)
	s, p := nodeOf(t, pool, scope), nodeOf(t, pool, project)

	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().WidenShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(),
			`INSERT INTO entity_membership_fields (cap_id, path)
			 SELECT c.id, 'name' FROM entity_membership_caps c WHERE c.permission = 1`); err != nil {
			return err
		}
		return graph.New().WidenShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead|rbac.PermissionUpdate)
	})

	if capped, ok := membership(t, pool, s, p); !ok || !capped {
		t.Errorf("share: found=%v capped=%v", ok, capped)
	}
	bits := capBits(t, pool, s, p)
	if len(bits) != 2 || !bits[1] || !bits[2] {
		t.Errorf("caps = %v, want READ and UPDATE on every field", bits)
	}
	if got := countOf(t, pool, "entity_membership_fields"); got != 0 {
		t.Errorf("entity_membership_fields = %d, want the paths of a widened bit gone", got)
	}
}

func TestWidenShareLeavesOwn(t *testing.T) {
	pool := newPool(t)
	scope, project := domainID(), projectID()
	provisionAll(t, pool, scope)
	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{scope})
	})

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().WidenShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead)
	})

	if capped, ok := membership(t, pool, nodeOf(t, pool, scope), nodeOf(t, pool, project)); !ok || capped {
		t.Errorf("own: found=%v capped=%v, want it untouched", ok, capped)
	}
	if got := countOf(t, pool, "entity_membership_caps"); got != 0 {
		t.Errorf("entity_membership_caps = %d, want 0", got)
	}
}

func TestNarrowUnshareAndUnshareIfEmpty(t *testing.T) {
	pool := newPool(t)
	scope, project := domainID(), projectID()
	provisionAll(t, pool, scope, project)
	s, p := nodeOf(t, pool, scope), nodeOf(t, pool, project)
	run := func(fn func(w *graph.Writer, tx pgx.Tx) error) {
		t.Helper()
		mustTx(t, pool, func(tx pgx.Tx) error { return fn(graph.New(), tx) })
	}
	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.WidenShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead|rbac.PermissionUpdate)
	})

	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.NarrowShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead)
	})
	if bits := capBits(t, pool, s, p); len(bits) != 1 || !bits[2] {
		t.Errorf("caps = %v, want UPDATE only", bits)
	}
	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.UnshareIfEmpty(t.Context(), tx, graph.Link{Scope: scope, Entity: project})
	})
	if _, ok := membership(t, pool, s, p); !ok {
		t.Error("a share with a cap row went")
	}

	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.NarrowShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionUpdate)
	})
	if _, ok := membership(t, pool, s, p); !ok {
		t.Error("narrowing removed the share itself")
	}
	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.UnshareIfEmpty(t.Context(), tx, graph.Link{Scope: scope, Entity: project})
	})
	if _, ok := membership(t, pool, s, p); ok {
		t.Error("an empty share stayed")
	}

	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.WidenShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead)
	})
	run(func(w *graph.Writer, tx pgx.Tx) error {
		return w.Unshare(t.Context(), tx, graph.Link{Scope: scope, Entity: project})
	})
	if _, ok := membership(t, pool, s, p); ok {
		t.Error("the share stayed after Unshare")
	}
	if got := countOf(t, pool, "entity_membership_caps"); got != 0 {
		t.Errorf("entity_membership_caps = %d, want 0", got)
	}
}

func TestUnshareLeavesOwn(t *testing.T) {
	pool := newPool(t)
	scope, project := domainID(), projectID()
	provisionAll(t, pool, scope)
	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{scope})
	})

	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().Unshare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}); err != nil {
			return err
		}
		return graph.New().NarrowShare(t.Context(), tx, graph.Link{Scope: scope, Entity: project}, rbac.PermissionRead)
	})

	if capped, ok := membership(t, pool, nodeOf(t, pool, scope), nodeOf(t, pool, project)); !ok || capped {
		t.Errorf("own: found=%v capped=%v, want it untouched", ok, capped)
	}
}

// A member that a governed node holds is reached by the scope but is not a direct member of it.
func TestDirectMembersLeavesOutWhatAGovernedNodeHolds(t *testing.T) {
	pool := newPool(t)
	project, group := projectID(), entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	user := func() entity.RuntimeID { return entity.RuntimeID{Type: "user", UUID: uuid.Must(uuid.NewV7())} }
	own, shared, through := user(), user(), user()
	provisionAll(t, pool, project, group, own, shared, through)

	var direct, reached []uuid.UUID
	mustTx(t, pool, func(tx pgx.Tx) error {
		g := graph.New()
		if err := g.CreatedIn(t.Context(), tx, own, []entity.RuntimeID{project}); err != nil {
			return err
		}
		if err := g.ResetShare(t.Context(), tx, graph.Link{Scope: project, Entity: shared}, rbac.PermissionRead); err != nil {
			return err
		}
		if err := g.Govern(t.Context(), tx, graph.Link{Scope: project, Entity: group}, rbac.PermissionRead); err != nil {
			return err
		}
		if err := g.WidenShare(t.Context(), tx, graph.Link{Scope: group, Entity: through}, rbac.PermissionRead); err != nil {
			return err
		}
		members := []entity.RuntimeID{own, shared, through}
		var err error
		if direct, err = g.DirectMembers(t.Context(), tx, project, members); err != nil {
			return err
		}
		reached, err = g.Reached(t.Context(), tx, project, members)
		return err
	})

	want := []uuid.UUID{own.UUID, shared.UUID}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	slices.SortFunc(direct, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if !slices.Equal(direct, want) {
		t.Errorf("direct members = %v, want %v", direct, want)
	}
	if len(reached) != 3 {
		t.Errorf("reached members = %v, want all three", reached)
	}
}
