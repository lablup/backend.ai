package graph_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// The expected rows follow the Python write ops on origin/main,
// ai.backend.manager.repositories.ops.v2.graph_write.V2GraphWriteOpsBase and
// entity_write.V2EntityWriteOps:
//
//	_provision(e)       virtual_entities(type, id); entity_memberships(n, n, capped=false);
//	                    scope_bindings(n, n, cap=NULL)
//	_created_in(S, e)   for each scope s: entity_memberships(s, e, capped=false) with its
//	                    cap rows deleted; scope_bindings(e, s, cap=NULL)
//	_teardown(e)        the node (the relations go by FK), entity_labels of e and of the
//	                    roles and shares the cascade takes
//	_create_preset_roles(e)
//	                    roles(source=system, status=active, preset, scope=e), the role
//	                    provisioned and created in e, permissions(role, type, bit != 0)

func domainID() entity.RuntimeID {
	return entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
}

func inTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return dbtest.InTx(t, pool, fn)
}

func mustTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) {
	t.Helper()
	if err := inTx(t, pool, fn); err != nil {
		t.Fatal(err)
	}
}

// newPool returns a migrated database without the graph nodes the migrations seed (the cascade
// removes their edges), so the tests count only the rows they write.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), `DELETE FROM virtual_entities`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func queryOne[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func nodeOf(t *testing.T, pool *pgxpool.Pool, id entity.RuntimeID) uuid.UUID {
	t.Helper()
	return queryOne[uuid.UUID](t, pool,
		`SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, string(id.Type), id.UUID)
}

func countOf(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	// The queries are spelled for tools/dbuses to read the tables.
	query, ok := map[string]string{
		"entity_labels":            "SELECT count(*) FROM entity_labels",
		"entity_membership_caps":   "SELECT count(*) FROM entity_membership_caps",
		"entity_membership_fields": "SELECT count(*) FROM entity_membership_fields",
		"entity_memberships":       "SELECT count(*) FROM entity_memberships",
		"entity_shares":            "SELECT count(*) FROM entity_shares",
		"roles":                    "SELECT count(*) FROM roles",
		"scope_bindings":           "SELECT count(*) FROM scope_bindings",
		"virtual_entities":         "SELECT count(*) FROM virtual_entities",
	}[table]
	if !ok {
		t.Fatalf("no count of %s", table)
	}
	return queryOne[int](t, pool, query)
}

// membership returns the capped flag of the own edge scope -> member, and whether it exists.
func membership(t *testing.T, pool *pgxpool.Pool, scope, member uuid.UUID) (capped, found bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(),
		`SELECT capped FROM entity_memberships WHERE virtual_entity_id = $1 AND member_entity_id = $2`,
		scope, member).Scan(&capped)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return capped, true
}

// binding returns the govern edge scope -> node and whether it exists; its cap must be NULL.
func binding(t *testing.T, pool *pgxpool.Pool, node, scope uuid.UUID) bool {
	t.Helper()
	var capBits *int16
	err := pool.QueryRow(t.Context(),
		`SELECT permission_cap FROM scope_bindings WHERE virtual_entity_id = $1 AND scope_entity_id = $2`,
		node, scope).Scan(&capBits)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	if capBits != nil {
		t.Fatalf("scope binding %s -> %s has cap %d, want NULL", node, scope, *capBits)
	}
	return true
}

func TestProvisionGlobalWritesNodeSelfOwnSelfGovern(t *testing.T) {
	pool := newPool(t)
	id := domainID()
	mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, id) })

	n := nodeOf(t, pool, id)
	if capped, ok := membership(t, pool, n, n); !ok || capped {
		t.Errorf("self own: found=%v capped=%v, want found and not capped", ok, capped)
	}
	if !binding(t, pool, n, n) {
		t.Error("self govern is missing")
	}
	if got := countOf(t, pool, "virtual_entities"); got != 1 {
		t.Errorf("virtual_entities = %d, want 1", got)
	}
	if got := countOf(t, pool, "entity_memberships"); got != 1 {
		t.Errorf("entity_memberships = %d, want 1", got)
	}
	if got := countOf(t, pool, "scope_bindings"); got != 1 {
		t.Errorf("scope_bindings = %d, want 1", got)
	}
}

func TestProvisionGlobalIsIdempotent(t *testing.T) {
	pool := newPool(t)
	id := domainID()
	for range 2 {
		mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, id) })
	}
	for _, table := range []string{"virtual_entities", "entity_memberships", "scope_bindings"} {
		if got := countOf(t, pool, table); got != 1 {
			t.Errorf("%s = %d, want 1", table, got)
		}
	}
}

func TestProvisionInOwnsAndGovernsByScopes(t *testing.T) {
	pool := newPool(t)
	scopeA, scopeB := domainID(), domainID()
	project := entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, scopeA); err != nil {
			return err
		}
		if err := graph.New().ProvisionGlobal(t.Context(), tx, scopeB); err != nil {
			return err
		}
		// A repeated scope is written once.
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{scopeA, scopeB, scopeA})
	})

	p, a, b := nodeOf(t, pool, project), nodeOf(t, pool, scopeA), nodeOf(t, pool, scopeB)
	if capped, ok := membership(t, pool, p, p); !ok || capped {
		t.Errorf("self own: found=%v capped=%v", ok, capped)
	}
	if !binding(t, pool, p, p) {
		t.Error("self govern is missing")
	}
	for name, scope := range map[string]uuid.UUID{"A": a, "B": b} {
		if capped, ok := membership(t, pool, scope, p); !ok || capped {
			t.Errorf("scope %s own: found=%v capped=%v, want found and not capped", name, ok, capped)
		}
		if !binding(t, pool, p, scope) {
			t.Errorf("scope %s govern is missing", name)
		}
	}
	// 3 self owns + 2 scope owns, 3 self governs + 2 scope governs.
	if got := countOf(t, pool, "entity_memberships"); got != 5 {
		t.Errorf("entity_memberships = %d, want 5", got)
	}
	if got := countOf(t, pool, "scope_bindings"); got != 5 {
		t.Errorf("scope_bindings = %d, want 5", got)
	}
}

func TestProvisionInTurnsAShareIntoOwn(t *testing.T) {
	pool := newPool(t)
	scope, project := domainID(), entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, scope); err != nil {
			return err
		}
		return graph.New().ProvisionGlobal(t.Context(), tx, project)
	})
	s, p := nodeOf(t, pool, scope), nodeOf(t, pool, project)
	membershipID := queryOne[uuid.UUID](t, pool,
		`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, true) RETURNING id`, s, p)
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO entity_membership_caps (membership_id, permission) VALUES ($1, 1)`, membershipID); err != nil {
		t.Fatal(err)
	}

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{scope})
	})

	if capped, ok := membership(t, pool, s, p); !ok || capped {
		t.Errorf("own after share: found=%v capped=%v, want found and not capped", ok, capped)
	}
	if got := countOf(t, pool, "entity_membership_caps"); got != 0 {
		t.Errorf("entity_membership_caps = %d, want 0", got)
	}
}

func TestProvisionInWithoutScopes(t *testing.T) {
	pool := newPool(t)
	id := domainID()
	mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().ProvisionIn(t.Context(), tx, id, nil) })
	if got := countOf(t, pool, "entity_memberships"); got != 1 {
		t.Errorf("entity_memberships = %d, want only the self own", got)
	}
}

func TestProvisionInMissingScopeIsNotFound(t *testing.T) {
	pool := newPool(t)
	id, missing := domainID(), domainID()
	err := inTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{missing})
	})
	if !errors.Is(err, errcode.NotFound) {
		t.Fatalf("got %v, want NotFound", err)
	}
	if !strings.Contains(err.Error(), missing.UUID.String()) {
		t.Errorf("error does not name the missing scope: %v", err)
	}
	if got := countOf(t, pool, "virtual_entities"); got != 0 {
		t.Errorf("virtual_entities = %d, want 0 (rolled back)", got)
	}
}

func TestTeardownRemovesNodeRelationsAndLabels(t *testing.T) {
	pool := newPool(t)
	scope, project, other := domainID(), entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}, domainID()
	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, scope); err != nil {
			return err
		}
		if err := graph.New().ProvisionGlobal(t.Context(), tx, other); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, project, []entity.RuntimeID{scope})
	})
	for _, id := range []entity.RuntimeID{project, other} {
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, 'k', 'v')`,
			string(id.Type), id.UUID); err != nil {
			t.Fatal(err)
		}
	}

	mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().Teardown(t.Context(), tx, project) })

	if got := queryOne[int](t, pool, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, project.UUID); got != 0 {
		t.Errorf("node of the torn-down entity remains")
	}
	// Left: the two scope nodes with their self rows.
	for table, want := range map[string]int{"virtual_entities": 2, "entity_memberships": 2, "scope_bindings": 2, "entity_labels": 1} {
		if got := countOf(t, pool, table); got != want {
			t.Errorf("%s = %d, want %d", table, got, want)
		}
	}
}

func TestTeardownTakesRolesAndShares(t *testing.T) {
	pool := newPool(t)
	scope, shared, recipient := domainID(), domainID(), domainID()
	mustTx(t, pool, func(tx pgx.Tx) error {
		for _, id := range []entity.RuntimeID{scope, shared, recipient} {
			if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	role := entity.RuntimeID{Type: "role", UUID: queryOne[uuid.UUID](t, pool,
		`INSERT INTO roles (name, source, scope_type, scope_id) VALUES ('r', 'system', 'domain', $1) RETURNING id`, scope.UUID)}
	share := entity.RuntimeID{Type: "entity_share", UUID: queryOne[uuid.UUID](t, pool,
		`INSERT INTO entity_shares (recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id)
		 VALUES ('domain', $1, 'domain', $2) RETURNING id`, recipient.UUID, scope.UUID)}
	otherRole := queryOne[uuid.UUID](t, pool,
		`INSERT INTO roles (name, source, scope_type, scope_id) VALUES ('keep', 'system', 'domain', $1) RETURNING id`, shared.UUID)
	mustTx(t, pool, func(tx pgx.Tx) error {
		if err := graph.New().ProvisionIn(t.Context(), tx, role, []entity.RuntimeID{scope}); err != nil {
			return err
		}
		if err := graph.New().ProvisionGlobal(t.Context(), tx, share); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(),
			`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ('role', $1, 'k', 'v'), ('entity_share', $2, 'k', 'v')`,
			role.UUID, share.UUID); err != nil {
			return err
		}
		return nil
	})

	mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().Teardown(t.Context(), tx, scope) })

	for table, want := range map[string]int{"roles": 1, "entity_shares": 0, "entity_labels": 0} {
		if got := countOf(t, pool, table); got != want {
			t.Errorf("%s = %d, want %d", table, got, want)
		}
	}
	if got := queryOne[uuid.UUID](t, pool, `SELECT id FROM roles`); got != otherRole {
		t.Errorf("remaining role = %s, want %s", got, otherRole)
	}
	// Left: the shared and the recipient nodes; the role and share nodes went with the scope.
	if got := countOf(t, pool, "virtual_entities"); got != 2 {
		t.Errorf("virtual_entities = %d, want 2", got)
	}
}

func TestTeardownWithoutNodeIsSilent(t *testing.T) {
	pool := newPool(t)
	mustTx(t, pool, func(tx pgx.Tx) error { return graph.New().Teardown(t.Context(), tx, domainID()) })
}
