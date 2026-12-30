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
func TestIngressesMigrationGivesEachBackendOne(t *testing.T) {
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

func TestIngressesMigrationStops(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		spoil string
		fix   string
		want  string
	}{
		"a row of the old type": {
			`INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('ingress', gen_random_uuid(), 'k', 'v')`,
			`DELETE FROM public.entity_labels WHERE entity_type = 'ingress'`,
			"entity_labels (1)",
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
