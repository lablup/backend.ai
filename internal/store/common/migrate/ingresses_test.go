package migrate_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const ingressesStep = "ingresses"

// ingressTargets is a deployment with an owner and a session with no user, both of one project,
// with a backend each and a second one of the deployment.
type ingressTargets struct {
	project, user, deployment, session uuid.UUID
}

func insertIngressTargets(t *testing.T, db *sql.DB) ingressTargets {
	t.Helper()
	ids := ingressTargets{project: uuid.Must(uuid.NewV7()), user: uuid.Must(uuid.NewV7()), deployment: uuid.Must(uuid.NewV7()), session: uuid.Must(uuid.NewV7())}
	// The rows of the targets name no domain or resource group.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	mustExec(t, db, `INSERT INTO public.deployments (id, name, owner_id, project_id, domain_id, resource_group_id, open_to_public, state, desired_state, state_changed_at, updated_at, replica_count)
		VALUES ($1, 'd', $2, $3, gen_random_uuid(), gen_random_uuid(), false, 'ready', 'ready', now(), now(), 1)`, ids.deployment, ids.user, ids.project)
	mustExec(t, db, `INSERT INTO public.sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, 's', 'interactive', 0, 1, gen_random_uuid(), $2, 'running', 'strict', '{}', 'running', now(), now())`, ids.session, ids.project)
	mustExec(t, db, `SET session_replication_role = origin`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id)
		VALUES ('project', $1), ('user', $2), ('deployment', $3), ('session', $4)`, ids.project, ids.user, ids.deployment, ids.session)
	mustExec(t, db, `INSERT INTO public.ingress_backends (entity_type, entity_id, port) VALUES ('deployment', $1, NULL), ('deployment', $1, 8000)`, ids.deployment)
	mustExec(t, db, `INSERT INTO public.ingress_backends (entity_type, entity_id, app_name) VALUES ('session', $1, 'jupyter')`, ids.session)
	return ids
}

// Each backend gets one ingress, owned and governed by itself and the project and the user of
// its target.
func TestMigration0134IngressesMigrationGivesEachBackendOne(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressesStep)
	insertIngressTargets(t, db)
	backends := queryText(t, db, `SELECT string_agg(concat_ws(' ', id, entity_type, entity_id, app_name, port), ',' ORDER BY id) FROM public.ingress_backends`)

	mustUpThrough(t, db, ingressesStep)

	wantText(t, db, backends, `SELECT string_agg(concat_ws(' ', id, entity_type, entity_id, app_name, port), ',' ORDER BY id) FROM public.ingress_backends`)
	wantText(t, db, "3 3 3", `SELECT concat_ws(' ', (SELECT count(*) FROM public.ingresses), (SELECT count(DISTINCT ingress_id) FROM public.ingress_backends),
		(SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'ingress'))`)
	const holders = `SELECT string_agg(t.kind || ':' || t.holders, ' ' ORDER BY t.kind, t.holders) FROM (
		SELECT i.entity_type AS kind, (SELECT string_agg(h.entity_type, ',' ORDER BY h.entity_type) FROM %s
			WHERE %s = n.id) AS holders
		FROM public.ingresses i JOIN public.virtual_entities n ON n.entity_type = 'ingress' AND n.entity_id = i.id) t`
	want := "deployment:ingress,project,user deployment:ingress,project,user session:ingress,project"
	wantText(t, db, want, fmt.Sprintf(holders, "public.entity_memberships m JOIN public.virtual_entities h ON h.id = m.virtual_entity_id", "m.member_entity_id"))
	wantText(t, db, want, fmt.Sprintf(holders, "public.scope_bindings s JOIN public.virtual_entities h ON h.id = s.scope_entity_id", "s.virtual_entity_id"))
}

func TestMigration0134IngressesMigrationStops(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		spoil string
		fix   string
		want  string
	}{
		"a row of the old type": {
			`INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('ingress', gen_random_uuid(), 'k', 'v')`,
			`DELETE FROM public.entity_labels WHERE entity_type = 'ingress'`,
			"ingress_gateway: entity_labels (SQLSTATE",
		},
		"an audit record of the old type": {
			`INSERT INTO public.audit_logs (entity_type, operation, action_name, action_id, description, status)
				VALUES ('ingress', 'create', 'create_ingress', gen_random_uuid(), 'd', 'success')`,
			`UPDATE public.audit_logs SET entity_type = 'ingress_gateway', action_name = 'create_ingress_gateway' WHERE entity_type = 'ingress'`,
			"ingress_gateway: audit_logs (SQLSTATE",
		},
		"an audit scope of the old type": {
			`SET session_replication_role = replica;
				INSERT INTO public.audit_log_scopes (audit_log_id, scope_type, scope_id) VALUES (gen_random_uuid(), 'ingress', gen_random_uuid());
				SET session_replication_role = origin`,
			`UPDATE public.audit_log_scopes SET scope_type = 'ingress_gateway' WHERE scope_type = 'ingress'`,
			"ingress_gateway: audit_log_scopes (SQLSTATE",
		},
		"a history row of the old type": {
			`INSERT INTO public.transition_history (target_type, target_id, category, to_state, actor_type, result)
				VALUES ('ingress', gen_random_uuid(), 'state', 'ready', 'worker', 'success')`,
			`UPDATE public.transition_history SET target_type = 'ingress_gateway' WHERE target_type = 'ingress'`,
			"ingress_gateway: transition_history (SQLSTATE",
		},
		"a runtime object and observation of the old type": {
			`WITH o AS (INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id)
					VALUES ('k', 'x', 'ingress', gen_random_uuid()) RETURNING id, target_type, target_id)
				INSERT INTO public.runtime_observations (runtime_object_id, target_type, target_id, observed_state, observed_at)
				SELECT id, target_type, target_id, 'ready', now() FROM o`,
			`UPDATE public.runtime_objects SET target_type = 'ingress_gateway' WHERE target_type = 'ingress'`,
			"ingress_gateway: runtime_objects, runtime_observations (SQLSTATE",
		},
		"a notification delivery of the old type": {
			`SET session_replication_role = replica;
				INSERT INTO public.notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id)
					VALUES (gen_random_uuid(), gen_random_uuid(), now(), 'ingress', gen_random_uuid());
				SET session_replication_role = origin`,
			`UPDATE public.notification_deliveries SET target_type = 'ingress_gateway' WHERE target_type = 'ingress'`,
			"ingress_gateway: notification_deliveries (SQLSTATE",
		},
		"a user with no node": {
			`DELETE FROM public.virtual_entities WHERE entity_type = 'user'`,
			`INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'user', owner_id FROM public.deployments`,
			"deployment",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openBefore(t, ingressesStep)
			ids := insertIngressTargets(t, db)
			mustExec(t, db, c.spoil)

			err := upThrough(t, db, ingressesStep)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("up = %v, want %q", err, c.want)
			}
			if name == "a user with no node" && !strings.Contains(err.Error(), ids.deployment.String()) {
				t.Errorf("up = %v, want the target id", err)
			}
			wantText(t, db, "", `SELECT coalesce(to_regclass('public.ingresses')::text, '')`)

			// The run again after the row is put right applies the file, and one more changes nothing.
			mustExec(t, db, c.fix)
			mustUpThrough(t, db, ingressesStep)
			mustUpThrough(t, db, ingressesStep)
			wantText(t, db, "3", `SELECT count(*)::text FROM public.ingresses`)
		})
	}
}
