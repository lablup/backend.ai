package migrate_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/dbtest/ruletest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/migrations"
)

const asDeploymentsStep = "model_deployments_as_deployments"

// The ids of asDeploymentsRows. The deployment d1 is a model deployment and d2 is not.
func asDeploymentsIDs(q string) string {
	pairs := []string{}
	for i, name := range []string{
		"project", "domain", "d1", "d2", "mdRead", "depRead", "twoRoles", "bothFields", "splitFields",
		"shared", "revoked", "leftover", "domainRole", "preset", "audit", "d3",
	} {
		pairs = append(pairs, "{"+name+"}", asDeploymentsID(i+1))
	}
	return strings.NewReplacer(pairs...).Replace(q)
}

func asDeploymentsID(n int) string {
	var id uuid.UUID
	id[0], id[6], id[8], id[15] = 1, 0x70, 0x80, byte(n)
	return id.String()
}

// asDeploymentsRows are a model deployment and a deployment of a project of a domain, with a user
// for each way of holding a permission on them.
const asDeploymentsRows = `
SET session_replication_role = replica;
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
	('domain', '{domain}'), ('project', '{project}'), ('deployment', '{d1}'), ('deployment', '{d2}'), ('model_deployment', '{d1}'),
	('user', '{shared}'), ('user', '{revoked}'), ('user', '{leftover}');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT v.id, v.id, false FROM public.virtual_entities v ON CONFLICT DO NOTHING;
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id) SELECT v.id, v.id FROM public.virtual_entities v ON CONFLICT DO NOTHING;
-- The project owns and governs both nodes of d1 and the deployment d2; the domain governs them, the
-- model deployment node under a cap.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, false FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_type = 'project' AND d.entity_id IN ('{d1}', '{d2}');
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT d.id, s.id FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_type = 'project' AND d.entity_id IN ('{d1}', '{d2}');
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT d.id, s.id, CASE d.entity_type WHEN 'model_deployment' THEN 1 ELSE 31 END FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_type = 'domain' AND d.entity_id IN ('{d1}', '{d2}');

-- d3 is a model deployment whose project edges are on the deployment node only.
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('deployment', '{d3}'), ('model_deployment', '{d3}');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT v.id, v.id, false FROM public.virtual_entities v WHERE v.entity_id = '{d3}';
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT v.id, v.id FROM public.virtual_entities v WHERE v.entity_id = '{d3}';
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, false FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_type = 'project' AND d.entity_type = 'deployment' AND d.entity_id = '{d3}';
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT d.id, s.id FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_type = 'project' AND d.entity_type = 'deployment' AND d.entity_id = '{d3}';
-- The recipient of the capped share holds an uncapped edge on the deployment node of d1.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, false FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_id = '{shared}' AND d.entity_type = 'deployment' AND d.entity_id = '{d1}';

-- A share of the model deployment, one that was revoked, and a capped edge left on the deployment.
INSERT INTO public.entity_shares (id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status, created_at, updated_at) VALUES
	('{shared}', 'user', '{shared}', 'model_deployment', '{d1}', 1, 'accepted', now(), now()),
	('{revoked}', 'user', '{revoked}', 'model_deployment', '{d1}', 1, 'revoked', now(), now());
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, true FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_id = '{shared}' AND d.entity_type = 'model_deployment' AND d.entity_id = '{d1}';
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s.id, d.id, true FROM public.virtual_entities s, public.virtual_entities d
WHERE s.entity_id = '{leftover}' AND d.entity_type = 'deployment' AND d.entity_id = '{d1}';
INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT id, 1, true FROM public.entity_memberships WHERE capped;

-- A role of the project for each user; those of the shares are of their own scope.
CREATE TEMPORARY TABLE grants (u uuid, scope_type text, scope_id uuid, entity_type text, permission smallint, all_fields boolean, field text);
INSERT INTO grants VALUES
	('{mdRead}', 'project', '{project}', 'model_deployment', 1, true, NULL),
	('{depRead}', 'project', '{project}', 'deployment', 1, true, NULL),
	('{twoRoles}', 'project', '{project}', 'model_deployment', 2, true, NULL),
	('{bothFields}', 'project', '{project}', 'deployment', 2, false, 'name'),
	('{bothFields}', 'project', '{project}', 'model_deployment', 2, true, NULL),
	('{splitFields}', 'project', '{project}', 'deployment', 2, false, 'name'),
	('{splitFields}', 'project', '{project}', 'model_deployment', 2, false, 'tags'),
	('{shared}', 'user', '{shared}', 'model_deployment', 1, true, NULL),
	('{shared}', 'user', '{shared}', 'model_deployment', 2, true, NULL),
	('{revoked}', 'user', '{revoked}', 'model_deployment', 1, true, NULL),
	('{leftover}', 'user', '{leftover}', 'deployment', 1, true, NULL),
	('{domainRole}', 'domain', '{domain}', 'model_deployment', 1, true, NULL),
	('{domainRole}', 'domain', '{domain}', 'model_deployment', 2, true, NULL);
INSERT INTO public.roles (id, name, source, state, scope_type, scope_id)
SELECT DISTINCT u, u::text, 'custom', 'ready', scope_type, scope_id FROM grants;
INSERT INTO public.role_user_relations (user_id, role_id) SELECT DISTINCT u, u FROM grants;
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) SELECT u, entity_type, permission, all_fields FROM grants;
INSERT INTO public.permission_fields (permission_id, path)
SELECT p.id, g.field FROM grants g JOIN public.permissions p
	ON p.role_id = g.u AND p.entity_type = g.entity_type AND p.permission = g.permission WHERE g.field IS NOT NULL;
-- A second role of twoRoles holds the READ of deployments.
INSERT INTO public.roles (id, name, source, state, scope_type, scope_id) VALUES (uuid_generate_v7(), 'second', 'custom', 'ready', 'project', '{project}');
INSERT INTO public.role_user_relations (user_id, role_id) SELECT '{twoRoles}', id FROM public.roles WHERE name = 'second';
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) SELECT id, 'deployment', 1, true FROM public.roles WHERE name = 'second';
DROP TABLE grants;

INSERT INTO public.role_presets (id, name, scope_type) VALUES ('{preset}', 'union', 'project');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('{preset}', 'deployment', 1), ('{preset}', 'model_deployment', 1), ('{preset}', 'model_deployment', 2);

INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES
	('deployment', '{d1}', 'tier', 'dep'), ('model_deployment', '{d1}', 'tier', 'model'), ('model_deployment', '{d1}', 'team', 'a');
INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES
	('deployment', '{d1}', 'f', '1'), ('model_deployment', '{d1}', 'f', '1'), ('model_deployment', '{d1}', 'f', '2');
INSERT INTO public.audit_logs (id, entity_type, operation, action_name, entity_id, action_id, description, status)
	VALUES ('{audit}', 'model_deployment', 'update', 'update_model_deployment', '{d1}', uuid_generate_v7(), '', 'success');
INSERT INTO public.audit_log_scopes (audit_log_id, scope_type, scope_id) VALUES ('{audit}', 'model_deployment', '{d1}'), ('{audit}', 'deployment', '{d1}');
SET session_replication_role = origin;
`

func openAsDeployments(t *testing.T) (*pgxpool.Pool, *sql.DB) {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, asDeploymentsStep, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	mustExec(t, db, asDeploymentsIDs(asDeploymentsRows))
	return pool, db
}

// node is a node of the permission graph, by its type and the placeholder of its id.
type node struct{ typ, id string }

// decided is what the gate grants each user on the node.
func decided(t *testing.T, pool *pgxpool.Pool, on node, users []string) map[string]rbac.Permission {
	t.Helper()
	out := map[string]rbac.Permission{}
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		id := entity.RuntimeID{Type: entity.Type(on.typ), UUID: uuid.MustParse(asDeploymentsIDs(on.id))}
		for _, u := range users {
			p := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse(asDeploymentsIDs("{" + u + "}"))), Role: rbac.User}
			got, err := ruletest.Owned(t.Context(), tx, p, []entity.RuntimeID{id})
			if err != nil {
				return err
			}
			out[u] = got[id]
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// runBlock runs the one DO block of the migration and returns its notices.
func runBlock(t *testing.T, pool *pgxpool.Pool, step string) []string {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*_"+step+".sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("migration %s: %v, %v", step, names, err)
	}
	file, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	_, block, _ := strings.Cut(string(file), "-- +goose StatementBegin")
	block, _, _ = strings.Cut(block, "-- +goose StatementEnd")
	var notices []string
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), block); err != nil {
		t.Fatal(err)
	}
	return notices
}

func TestMigration0114ModelDeploymentsAsDeploymentsKeepsWhatEachUserMayDo(t *testing.T) {
	t.Parallel()
	pool, db := openAsDeployments(t)
	users := []string{"mdRead", "depRead", "twoRoles", "bothFields", "splitFields", "shared", "revoked", "leftover", "domainRole"}
	const read, update = rbac.PermissionRead, rbac.PermissionUpdate
	// What the gate decided before on a model deployment, and after on its deployment. Only the
	// users whose role holds one of the two types gain, on the other type.
	cases := []struct {
		name string
		on   node
		want map[string]rbac.Permission
	}{
		{"model deployment before", node{"model_deployment", "{d1}"}, map[string]rbac.Permission{"mdRead": read, "twoRoles": update, "bothFields": update, "shared": read, "domainRole": read}},
		{"deployment before", node{"deployment", "{d2}"}, map[string]rbac.Permission{"depRead": read, "twoRoles": read, "leftover": 0}},
	}
	for _, c := range cases {
		wantDecided(t, c.name, decided(t, pool, c.on, users), c.want)
	}

	notices := runBlock(t, pool, asDeploymentsStep)
	for _, want := range []string{
		"moved 2 model deployment nodes", "10 roles and 1 role presets become wider", "removed 3 and changed 2 edges",
		asDeploymentsIDs("left with no owning scope: 1 rows (at most 20 listed): {d3}"), "dropped 1 deployment labels",
	} {
		if !slices.ContainsFunc(notices, func(n string) bool { return strings.Contains(n, want) }) {
			t.Errorf("notices %q lack %q", notices, want)
		}
	}

	wantDecided(t, "model deployment after", decided(t, pool, node{"deployment", "{d1}"}, users),
		map[string]rbac.Permission{"mdRead": read, "depRead": read, "twoRoles": read | update, "bothFields": update, "shared": read, "domainRole": read})
	// The edges of d3 gave nothing on the model deployment, so they give nothing after.
	wantDecided(t, "edges of the deployment node only", decided(t, pool, node{"deployment", "{d3}"}, users), nil)

	// The merge of a role widens it on the deployments that nothing owns too.
	wantDecided(t, "deployment after", decided(t, pool, node{"deployment", "{d2}"}, users),
		map[string]rbac.Permission{"mdRead": read, "depRead": read, "twoRoles": read | update, "bothFields": update, "domainRole": read | update})

	q := func(want, query string) { wantText(t, db, want, asDeploymentsIDs(query)) }
	q("0", `SELECT (SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'model_deployment')
		+ (SELECT count(*) FROM public.permissions WHERE entity_type = 'model_deployment')
		+ (SELECT count(*) FROM public.role_permission_presets WHERE entity_type = 'model_deployment')
		+ (SELECT count(*) FROM public.entity_labels WHERE entity_type = 'model_deployment')
		+ (SELECT count(*) FROM public.entity_fields WHERE entity_type = 'model_deployment')
		+ (SELECT count(*) FROM public.entity_shares WHERE target_entity_type = 'model_deployment')`)
	q("true", `SELECT all_fields::text FROM public.permissions WHERE role_id = '{bothFields}' AND entity_type = 'deployment'`)
	q("0", `SELECT count(*) FROM public.permission_fields f JOIN public.permissions p ON p.id = f.permission_id WHERE p.role_id = '{bothFields}'`)
	q("false name,tags", `SELECT p.all_fields::text || ' ' || string_agg(f.path, ',' ORDER BY f.path) FROM public.permissions p
		JOIN public.permission_fields f ON f.permission_id = p.id WHERE p.role_id = '{splitFields}' GROUP BY p.all_fields`)
	q("1,2", `SELECT string_agg(permission::text, ',' ORDER BY permission) FROM public.role_permission_presets WHERE role_preset_id = '{preset}'`)
	q("accepted,revoked", `SELECT string_agg(status, ',' ORDER BY status) FROM public.entity_shares WHERE target_entity_type = 'deployment'`)
	q("team=a,tier=model", `SELECT string_agg(key || '=' || value, ',' ORDER BY key) FROM public.entity_labels WHERE entity_type = 'deployment' AND entity_id = '{d1}'`)
	q("1,2", `SELECT string_agg(field_id, ',' ORDER BY field_id) FROM public.entity_fields WHERE entity_type = 'deployment'`)
	q("deployment update_model_deployment", `SELECT entity_type || ' ' || action_name FROM public.audit_logs`)
	q("deployment", `SELECT string_agg(scope_type, ',') FROM public.audit_log_scopes`)

	// The owner revokes the share by taking the edge of the recipient off the deployment.
	mustExec(t, db, asDeploymentsIDs(`DELETE FROM public.entity_memberships m USING public.virtual_entities s
		WHERE m.virtual_entity_id = s.id AND s.entity_id = '{shared}' AND m.capped`))
	wantDecided(t, "after the revoke", decided(t, pool, node{"deployment", "{d1}"}, []string{"shared"}), nil)

	// Applying it again moves nothing.
	if notices := runBlock(t, pool, asDeploymentsStep); !slices.ContainsFunc(notices, func(n string) bool { return strings.Contains(n, "moved 0 model deployment nodes") }) {
		t.Errorf("second run: %q", notices)
	}
}

// wantDecided compares got with want, where a user that want leaves out holds nothing.
func wantDecided(t *testing.T, name string, got, want map[string]rbac.Permission) {
	t.Helper()
	for u, p := range got {
		if p != want[u] {
			t.Errorf("%s: %s holds %d, want %d", name, u, p, want[u])
		}
	}
}

func TestMigration0114ModelDeploymentsAsDeploymentsStops(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		rows  string
		parts []string
	}{
		"a recipient with a live share of both types": {
			`INSERT INTO public.entity_shares (id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, permission_cap, status, created_at, updated_at)
				VALUES ('{leftover}', 'user', '{shared}', 'deployment', '{d1}', 1, 'pending', now(), now())`,
			[]string{"shared with one recipient", "{d1}", "{leftover}", "{shared}"},
		},
		"a model deployment node with no deployment node": {
			`DELETE FROM public.virtual_entities WHERE entity_type = 'deployment' AND entity_id = '{d1}'`,
			[]string{"no deployment node", "{d1}"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, db := openAsDeployments(t)
			mustExec(t, db, "SET session_replication_role = replica;\n"+asDeploymentsIDs(c.rows)+";\nSET session_replication_role = origin;")
			parts := make([]string, len(c.parts))
			for i, p := range c.parts {
				parts[i] = asDeploymentsIDs(p)
			}
			wantError(t, upThrough(t, db, asDeploymentsStep), parts...)
			wantText(t, db, "2", `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'model_deployment'`)
		})
	}
}

func TestMigration0114ModelDeploymentsAsDeploymentsApplies(t *testing.T) {
	t.Parallel()
	_, db := openAsDeployments(t)
	mustUpThrough(t, db, asDeploymentsStep)
	wantText(t, db, "0", `SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'model_deployment'`)
}
