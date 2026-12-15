package graph_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// addDomain inserts a domain row and returns its id.
func addDomain(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return queryOne[uuid.UUID](t, pool, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "d-"+uuid.Must(uuid.NewV7()).String())
}

// addUser inserts a user of the domain and returns its id.
func addUser(t *testing.T, pool *pgxpool.Pool, domain uuid.UUID) uuid.UUID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	return queryOne[uuid.UUID](t, pool, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domain)
}

// addRole inserts a ready role scoped to scope and returns its id.
func addRole(t *testing.T, pool *pgxpool.Pool, scope entity.RuntimeID, r roleOpts) uuid.UUID {
	t.Helper()
	return queryOne[uuid.UUID](t, pool,
		`INSERT INTO roles (name, source, state, auto_assign, role_preset_id, scope_type, scope_id)
		 VALUES ($1, 'system', 'ready', $2, $3, $4, $5) RETURNING id`,
		"r-"+uuid.Must(uuid.NewV7()).String(), r.autoAssign, r.preset, string(scope.Type), scope.UUID)
}

// roleOpts are the columns of a role a test sets.
type roleOpts struct {
	autoAssign bool
	preset     *uuid.UUID
}

// rolesHeld returns the roles the user holds.
func rolesHeld(t *testing.T, pool *pgxpool.Pool, user uuid.UUID) []uuid.UUID {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT role_id FROM role_user_relations WHERE user_id = $1 ORDER BY role_id`, user)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTeardownAllRemovesEveryNode(t *testing.T) {
	pool := newPool(t)
	a, b, c := domainID(), domainID(), domainID()
	provisionAll(t, pool, a, b, c)

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().TeardownAll(t.Context(), tx, []entity.RuntimeID{a, b, a})
	})

	if got := countOf(t, pool, "virtual_entities"); got != 1 {
		t.Errorf("virtual_entities = %d, want 1 (the node of c)", got)
	}
	_ = nodeOf(t, pool, c)
}

func TestEnrollSharesReadAndGrantsScopeRoles(t *testing.T) {
	pool := newPool(t)
	domain := addDomain(t, pool)
	user := addUser(t, pool, domain)
	project, userID := projectID(), entity.RuntimeID{Type: "user", UUID: user}
	provisionAll(t, pool, project, userID)
	auto := addRole(t, pool, project, roleOpts{autoAssign: true})
	_ = addRole(t, pool, project, roleOpts{})
	ownerPreset := queryOne[uuid.UUID](t, pool,
		`INSERT INTO role_presets (name, role_name_template, scope_type, auto_assign_to_owner) VALUES ($1, 'owner', 'project', true) RETURNING id`, "p-"+uuid.Must(uuid.NewV7()).String())
	owner := addRole(t, pool, project, roleOpts{preset: &ownerPreset})

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().Enroll(t.Context(), tx, graph.Link{Scope: project, Entity: userID}, false)
	})
	if capped, ok := membership(t, pool, nodeOf(t, pool, project), nodeOf(t, pool, userID)); !ok || !capped {
		t.Errorf("share: found=%v capped=%v, want a capped share", ok, capped)
	}
	if got := rolesHeld(t, pool, user); !slices.Equal(got, []uuid.UUID{auto}) {
		t.Errorf("roles of a member = %v, want [%v]", got, auto)
	}

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().Enroll(t.Context(), tx, graph.Link{Scope: project, Entity: userID}, true)
	})
	if got := rolesHeld(t, pool, user); len(got) != 2 || !slices.Contains(got, owner) || !slices.Contains(got, auto) {
		t.Errorf("roles of an owner = %v, want the auto_assign role and %v", got, owner)
	}
}

func TestMoveUserChangesDomainAndRoles(t *testing.T) {
	pool := newPool(t)
	from, to := addDomain(t, pool), addDomain(t, pool)
	user := addUser(t, pool, from)
	fromID, toID := entity.RuntimeID{Type: "domain", UUID: from}, entity.RuntimeID{Type: "domain", UUID: to}
	userID := entity.RuntimeID{Type: "user", UUID: user}
	provisionAll(t, pool, fromID, toID)
	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, userID, []entity.RuntimeID{fromID})
	})
	oldRole := addRole(t, pool, fromID, roleOpts{autoAssign: true})
	newRole := addRole(t, pool, toID, roleOpts{autoAssign: true})
	_ = addRole(t, pool, toID, roleOpts{})
	if _, err := pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user, oldRole); err != nil {
		t.Fatal(err)
	}

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().MoveUser(t.Context(), tx, userID, graph.Move{From: []entity.RuntimeID{fromID}, To: []entity.RuntimeID{toID}})
	})

	u, f, d := nodeOf(t, pool, userID), nodeOf(t, pool, fromID), nodeOf(t, pool, toID)
	if _, ok := membership(t, pool, f, u); ok {
		t.Error("the old domain still owns the user")
	}
	if capped, ok := membership(t, pool, d, u); !ok || capped {
		t.Errorf("new domain own: found=%v capped=%v", ok, capped)
	}
	if !binding(t, pool, u, d) {
		t.Error("the new domain does not govern the user")
	}
	if got := rolesHeld(t, pool, user); !slices.Equal(got, []uuid.UUID{newRole}) {
		t.Errorf("roles after the move = %v, want [%v]", got, newRole)
	}
}
