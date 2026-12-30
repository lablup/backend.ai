package migrate_test

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func poolExec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatalf("%v\n%s", err, query)
	}
}

func rowCount(t *testing.T, pool *pgxpool.Pool, query string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func insertUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	domain := insertID(t, pool, `INSERT INTO public.domains (name, state) VALUES ('d1', 'ready') RETURNING id`)
	return insertID(t, pool, `INSERT INTO public.users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u1', 'u1@example.com', $1, 'user', false,
			(SELECT id FROM public.resource_policies WHERE is_user_default), (SELECT id FROM public.storage_policies WHERE is_user_default) RETURNING id`, domain)
}

func insertDeploymentGroup(t *testing.T, pool *pgxpool.Pool, owner uuid.UUID) uuid.UUID {
	t.Helper()
	project := insertID(t, pool, `INSERT INTO public.projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy_id)
		SELECT domain_id, 'p1', 'general', 'ready', '{}', '{}', (SELECT id FROM public.resource_policies WHERE is_project_default)
		FROM public.users WHERE id = $1 RETURNING id`, owner)
	return insertID(t, pool, `INSERT INTO public.deployment_groups (project_id, owner_id, name, state) VALUES ($1, $2, 'g1', 'ready') RETURNING id`, project, owner)
}

func sessionNode(t *testing.T, pool *pgxpool.Pool) entity.RuntimeID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	poolExec(t, pool, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('session', $1)`, id)
	return entity.RuntimeID{Type: "session", UUID: id}
}

func insertBackend(t *testing.T, pool *pgxpool.Pool, target entity.RuntimeID) uuid.UUID {
	t.Helper()
	return insertID(t, pool, `WITH i AS (INSERT INTO public.ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO public.ingress_backends (entity_type, entity_id, app_name, ingress_id) SELECT entity_type, entity_id, 'jupyter', id FROM i RETURNING id`, target.UUID)
}

// frontendRow is a frontend to insert with the claims of its name and port.
type frontendRow struct {
	group uuid.UUID
	name  string
	port  int
}

func insertFrontend(t *testing.T, pool *pgxpool.Pool, r frontendRow) (uuid.UUID, error) {
	t.Helper()
	backend := insertBackend(t, pool, sessionNode(t, pool))
	return dbtest.InTxValue(t, pool, func(tx pgx.Tx) (uuid.UUID, error) {
		var id uuid.UUID
		if err := tx.QueryRow(t.Context(), `INSERT INTO public.ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port)
			VALUES ((SELECT ingress_id FROM public.ingress_backends WHERE id = $1), $2, $3, $4) RETURNING id`, backend, r.group, r.name, r.port).Scan(&id); err != nil {
			return id, err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO public.ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			VALUES ($1, $2, $3)`, r.group, r.name, id); err != nil {
			return id, err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO public.ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
			VALUES ($1, $2, $3)`, r.group, r.port, id)
		return id, err
	})
}

func mustInsertFrontend(t *testing.T, pool *pgxpool.Pool, r frontendRow) uuid.UUID {
	t.Helper()
	id, err := insertFrontend(t, pool, r)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// rename moves the current address of the frontend to the previous one and claims the new one,
// as an update of an address does.
func rename(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, r frontendRow) error {
	t.Helper()
	return dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `INSERT INTO public.ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			VALUES ($1, $2, $3) ON CONFLICT (ingress_frontend_id, ingress_gateway_group_id, subdomain) DO NOTHING`, r.group, r.name, id); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO public.ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
			VALUES ($1, $2, $3) ON CONFLICT (ingress_frontend_id, ingress_gateway_group_id, port) DO NOTHING`, r.group, r.port, id); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE public.ingress_frontends
			SET previous_ingress_gateway_group_id = ingress_gateway_group_id, previous_subdomain = subdomain, previous_port = port,
			ingress_gateway_group_id = $2, subdomain = $3, port = $4 WHERE id = $1`, id, r.group, r.name, r.port)
		return err
	})
}

const clearPrevious = `UPDATE public.ingress_frontends
	SET previous_ingress_gateway_group_id = NULL, previous_subdomain = NULL, previous_port = NULL WHERE id = $1`

func insertGroup(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	return insertID(t, pool, `INSERT INTO public.ingress_gateway_groups (name, purpose, network) VALUES ($1, 'public', 'external') RETURNING id`, name)
}

// A frontend that changes its group keeps the name and port of the previous group until the
// previous address is cleared.
func TestIngressFrontendGroupChangeKeepsThePreviousClaims(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	old, next := insertGroup(t, pool, "old"), insertGroup(t, pool, "next")
	first := mustInsertFrontend(t, pool, frontendRow{old, "a", 8443})
	if err := rename(t, pool, first, frontendRow{next, "a", 8443}); err != nil {
		t.Fatal(err)
	}

	_, err := insertFrontend(t, pool, frontendRow{old, "a", 443})
	wantViolation(t, err, "pk_ingress_frontend_subdomains")
	_, err = insertFrontend(t, pool, frontendRow{old, "b", 8443})
	wantViolation(t, err, "uq_ingress_frontend_ports_ingress_gateway_group_id_port")
	_, err = pool.Exec(t.Context(), `DELETE FROM public.ingress_gateway_groups WHERE id = $1`, old)
	wantViolation(t, err, "fk_ingress_frontends_previous_group_id_ingress_gateway_groups")

	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		for _, query := range []string{
			clearPrevious,
			`DELETE FROM public.ingress_frontend_subdomains s USING public.ingress_frontends f
				WHERE f.id = $1 AND s.ingress_frontend_id = f.id AND s.ingress_gateway_group_id <> f.ingress_gateway_group_id`,
			`DELETE FROM public.ingress_frontend_ports p USING public.ingress_frontends f
				WHERE f.id = $1 AND p.ingress_frontend_id = f.id AND p.ingress_gateway_group_id <> f.ingress_gateway_group_id`,
		} {
			if _, err := tx.Exec(t.Context(), query, first); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mustInsertFrontend(t, pool, frontendRow{old, "a", 8443})
}

// A name and a port other than 443 belong to one frontend of a group, its previous ones included.
func TestIngressFrontendAddressesAreUniqueInAGroup(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	public, authenticated := defaultGroup(t, pool, "public"), defaultGroup(t, pool, "authenticated")
	first := mustInsertFrontend(t, pool, frontendRow{public, "a", 443})
	mustInsertFrontend(t, pool, frontendRow{public, "b", 443})
	mustInsertFrontend(t, pool, frontendRow{public, "c", 8443})
	mustInsertFrontend(t, pool, frontendRow{authenticated, "a", 8443})

	_, err := insertFrontend(t, pool, frontendRow{public, "a", 443})
	wantViolation(t, err, "pk_ingress_frontend_subdomains")
	_, err = insertFrontend(t, pool, frontendRow{public, "d", 8443})
	wantViolation(t, err, "uq_ingress_frontend_ports_ingress_gateway_group_id_port")

	// Only the port changes, then only the name: the unchanged one is claimed once.
	if err := rename(t, pool, first, frontendRow{public, "a", 9443}); err != nil {
		t.Fatal(err)
	}
	_, err = insertFrontend(t, pool, frontendRow{public, "d", 9443})
	wantViolation(t, err, "uq_ingress_frontend_ports_ingress_gateway_group_id_port")
	if err := rename(t, pool, first, frontendRow{public, "e", 9443}); err != nil {
		t.Fatal(err)
	}
	_, err = insertFrontend(t, pool, frontendRow{public, "a", 443})
	wantViolation(t, err, "pk_ingress_frontend_subdomains")
	_, err = insertFrontend(t, pool, frontendRow{public, "e", 443})
	wantViolation(t, err, "pk_ingress_frontend_subdomains")
}

// A frontend refers to claims of its own, which stay while it names them.
func TestIngressFrontendClaimsAreChecked(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	group := defaultGroup(t, pool, "public")
	first := mustInsertFrontend(t, pool, frontendRow{group, "a", 8443})
	mustInsertFrontend(t, pool, frontendRow{group, "b", 9443})
	exec := func(query string, args ...any) error {
		_, err := pool.Exec(t.Context(), query, args...)
		return err
	}

	backend := insertBackend(t, pool, sessionNode(t, pool))
	wantViolation(t, exec(`INSERT INTO public.ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port) VALUES ((SELECT ingress_id FROM public.ingress_backends WHERE id = $1), $2, 'c', 443)`, backend, group),
		"fk_ingress_frontends_subdomain")
	wantViolation(t, exec(`UPDATE public.ingress_frontends SET subdomain = 'b' WHERE id = $1`, first), "fk_ingress_frontends_subdomain")
	wantViolation(t, exec(`UPDATE public.ingress_frontends SET port = 9443 WHERE id = $1`, first), "fk_ingress_frontends_port")
	wantViolation(t, exec(`UPDATE public.ingress_frontends SET previous_ingress_gateway_group_id = ingress_gateway_group_id, previous_subdomain = 'b', previous_port = 8443 WHERE id = $1`, first),
		"fk_ingress_frontends_previous_subdomain")
	wantViolation(t, exec(`UPDATE public.ingress_frontends SET previous_subdomain = 'a' WHERE id = $1`, first), "ck_ingress_frontends_previous")

	if err := rename(t, pool, first, frontendRow{group, "c", 10443}); err != nil {
		t.Fatal(err)
	}
	const dropName = `DELETE FROM public.ingress_frontend_subdomains WHERE ingress_frontend_id = $1 AND subdomain = 'a'`
	const dropPort = `DELETE FROM public.ingress_frontend_ports WHERE ingress_frontend_id = $1 AND port = 8443`
	wantViolation(t, exec(dropName, first), "fk_ingress_frontends_previous_subdomain")
	wantViolation(t, exec(dropPort, first), "fk_ingress_frontends_previous_port")
	// The check is at the commit, so one transaction may drop the claims before it clears the values.
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		for _, query := range []string{dropName, dropPort, clearPrevious} {
			if _, err := tx.Exec(t.Context(), query, first); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mustInsertFrontend(t, pool, frontendRow{group, "a", 8443})
}

// A frontend keeps its backend, and the target of the backend, until it is deleted; its claims
// and logins go with it, and the tokens of the ingress go with the ingress.
func TestIngressFrontendDeletes(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	group := insertGroup(t, pool, "g")
	frontend := mustInsertFrontend(t, pool, frontendRow{group, "a", 443})
	var backend, target uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT b.id, b.entity_id FROM public.ingress_backends b
		JOIN public.ingress_frontends f ON f.ingress_id = b.ingress_id WHERE f.id = $1`, frontend).Scan(&backend, &target); err != nil {
		t.Fatal(err)
	}
	hash := bytes.Repeat([]byte{1}, 32)
	user := insertUser(t, pool)
	issuer := insertDeploymentGroup(t, pool, user)
	const token = `INSERT INTO public.ingress_access_tokens (ingress_id, token_hash, expires_at, user_id, deployment_group_id)
		VALUES ((SELECT ingress_id FROM public.ingress_frontends WHERE id = $1), $2, now(), $3, $4)`
	poolExec(t, pool, token, frontend, hash, nil, nil)
	poolExec(t, pool, token, frontend, bytes.Repeat([]byte{2}, 32), user, nil)
	poolExec(t, pool, token, frontend, bytes.Repeat([]byte{3}, 32), nil, issuer)
	login := insertID(t, pool, `INSERT INTO public.login_sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, now()) RETURNING id`, hash, user)
	poolExec(t, pool, `INSERT INTO public.ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, state_hash, return_path)
		VALUES ($1, (SELECT ingress_id FROM public.ingress_frontends WHERE id = $1), $2, $3, '/lab?x=1')`, frontend, login, hash)

	_, err := pool.Exec(t.Context(), `DELETE FROM public.ingress_gateway_groups WHERE id = $1`, group)
	wantViolation(t, err, "fk_ingress_frontends_group_id_ingress_gateway_groups")
	// The issuing group and the user go with their tokens, and the user with its logins.
	poolExec(t, pool, `DELETE FROM public.deployment_groups WHERE id = $1`, issuer)
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_access_tokens`); n != 2 {
		t.Errorf("tokens after the delete of the issuing group = %d, want 2", n)
	}
	poolExec(t, pool, `DELETE FROM public.users WHERE id = $1`, user)
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_access_tokens`); n != 1 {
		t.Errorf("tokens after the delete of the user = %d, want 1", n)
	}
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_access_logins`); n != 0 {
		t.Errorf("logins after the delete of the user = %d", n)
	}
	// A login of another user goes with the frontend below.
	other := insertID(t, pool, `INSERT INTO public.users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'u2', 'u2@example.com', domain_id, 'user', false,
			(SELECT id FROM public.resource_policies WHERE is_user_default), (SELECT id FROM public.storage_policies WHERE is_user_default)
		FROM (SELECT id AS domain_id FROM public.domains WHERE name = 'd1') d RETURNING id`)
	session := insertID(t, pool, `INSERT INTO public.login_sessions (token_hash, user_id, expires_at)
		VALUES ($1, $2, now()) RETURNING id`, bytes.Repeat([]byte{2}, 32), other)
	poolExec(t, pool, `INSERT INTO public.ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, state_hash, return_path)
		VALUES ($1, (SELECT ingress_id FROM public.ingress_frontends WHERE id = $1), $2, $3, '/')`, frontend, session, hash)

	// An ingress with a frontend is not deleted.
	_, err = pool.Exec(t.Context(), `DELETE FROM public.ingresses WHERE entity_id = $1`, target)
	wantViolation(t, err, "fk_ingress_frontends_ingress_id_ingresses")
	teardown := func() error {
		return dbtest.InTx(t, pool, func(tx pgx.Tx) error {
			// The ingresses of the target go before its node.
			if _, err := tx.Exec(t.Context(), `DELETE FROM public.ingresses WHERE entity_id = $1`, target); err != nil {
				return err
			}
			return graph.New().TeardownAll(t.Context(), tx, []entity.RuntimeID{{Type: "session", UUID: target}})
		})
	}
	wantViolation(t, teardown(), "fk_ingress_frontends_ingress_id_ingresses")

	poolExec(t, pool, `DELETE FROM public.ingress_frontends WHERE id = $1`, frontend)
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_access_tokens`); n != 1 {
		t.Errorf("tokens after the delete of the frontend = %d, want 1", n)
	}
	for _, table := range []string{"ingress_frontend_subdomains", "ingress_frontend_ports", "ingress_access_logins"} {
		if n := rowCount(t, pool, `SELECT count(*) FROM public.`+table); n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
	if err := teardown(); err != nil {
		t.Fatal(err)
	}
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_access_tokens`); n != 0 {
		t.Errorf("tokens left after the delete of the ingress = %d", n)
	}
	if n := rowCount(t, pool, `SELECT count(*) FROM public.ingress_backends`); n != 0 {
		t.Errorf("backends left after the purge = %d", n)
	}
}

func TestIngressBackendAndAccessConstraints(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	group := defaultGroup(t, pool, "authenticated")
	frontend := mustInsertFrontend(t, pool, frontendRow{group, "a", 443})
	session := sessionNode(t, pool)
	insertBackend(t, pool, session)
	refused := func(constraint, query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(t.Context(), query, args...)
		wantViolation(t, err, constraint)
	}

	const backend = `WITH i AS (INSERT INTO public.ingresses (entity_type, entity_id) VALUES ('session', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO public.ingress_backends (entity_type, entity_id, app_name, port, ingress_id) SELECT entity_type, entity_id, $2::text, $3::integer, id FROM i`
	refused("uq_ingress_backends_entity_app_port", backend, session.UUID, "jupyter", nil)
	refused("ck_ingress_backends_app_name", backend, session.UUID, nil, nil)
	refused("ck_ingress_backends_port", backend, session.UUID, "vscode", 80)
	refused("uq_ingress_frontends_ingress_id_ingress_gateway_group_id", `INSERT INTO public.ingress_frontends (ingress_id, ingress_gateway_group_id, subdomain, port)
		SELECT ingress_id, ingress_gateway_group_id, 'b', 443 FROM public.ingress_frontends WHERE id = $1`, frontend)

	hash := bytes.Repeat([]byte{1}, 32)
	const token = `INSERT INTO public.ingress_access_tokens (ingress_id, token_hash, expires_at, user_id, deployment_group_id)
		VALUES ((SELECT ingress_id FROM public.ingress_frontends WHERE id = $1), $2, $3, $4, $5)`
	some := uuid.Must(uuid.NewV7())
	refused("ck_ingress_access_tokens_token_hash", token, frontend, hash[:31], "2100-01-01", nil, nil)
	refused("ck_ingress_access_tokens_expires_at", token, frontend, hash, nil, nil, nil)
	refused("ck_ingress_access_tokens_issuer", token, frontend, hash, "2100-01-01", some, some)

	const login = `INSERT INTO public.ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, state_hash, return_path)
		VALUES ($1, (SELECT ingress_id FROM public.ingress_frontends WHERE id = $1), $2, $3, $4)`
	for _, path := range []string{"", "lab", "//evil.example", `/\evil.example`, "https://evil.example/", "/\t/evil.example", "/\n/evil.example", "/lab\r", "/a\x7f"} {
		refused("ck_ingress_access_logins_return_path", login, frontend, some, hash, path)
	}

	// An ingress gateway takes the old and the new component token while one replaces the other.
	env := insertID(t, pool, `INSERT INTO public.execution_environments (name, kind) VALUES ('e1', 'fake') RETURNING id`)
	ingressGateway := insertID(t, pool, `INSERT INTO public.ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'other') RETURNING id`, group, env)
	const component = `INSERT INTO public.ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`
	poolExec(t, pool, component, ingressGateway, hash)
	poolExec(t, pool, component, ingressGateway, bytes.Repeat([]byte{2}, 32))
	refused("pk_ingress_component_tokens", component, ingressGateway, hash)
}
