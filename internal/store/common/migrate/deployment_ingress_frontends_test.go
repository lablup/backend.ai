package migrate_test

import (
	"database/sql"
	"testing"
)

const deploymentFrontendsStep = "deployment_ingress_frontends"

// routeCase is a deployment made before the frontends and the frontend the file makes for it.
type routeCase struct {
	name    string
	open    bool
	state   string
	desired string
	// chosen is the route_port of the deployment; nil is the first port.
	chosen *int
	// ports are the protocols of the ports of the revision, numbered from 8000.
	ports []string
	// model names a runtime variant in the model revision of the revision.
	model bool
	// target puts the revision as the target of the deployment, not the current one of its
	// primary replica group.
	target bool
	// want is the group of the frontend and the port of its backend; empty is no frontend.
	want string
}

func insertRoute(t *testing.T, db *sql.DB, c routeCase) string {
	t.Helper()
	revision := queryID(t, db, `SELECT public.uuid_generate_v7()`)
	group := queryID(t, db, `SELECT public.uuid_generate_v7()`)
	var current, target *string
	if c.target {
		target = &revision
	} else {
		current = &revision
	}
	id := queryID(t, db, `INSERT INTO public.deployments (id, name, owner_id, project_id, domain_id, resource_group_id, open_to_public, route_port,
			state, desired_state, state_changed_at, updated_at, replica_count, primary_replica_group_id, target_revision_id, terminated_at)
		VALUES (public.uuid_generate_v7(), $1, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), $2, $3,
			$4, $5, now(), now(), 1, $6, $7, CASE WHEN $8::boolean THEN now() END) RETURNING id`, c.name, c.open, c.chosen, c.state, c.desired, group, target, c.state == "terminated")
	mustExec(t, db, `INSERT INTO public.replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at)
		VALUES ($1, $2, $3, gen_random_uuid(), 'ready', now())`, group, id, current)
	mustExec(t, db, `INSERT INTO public.deployment_revisions (id, deployment_id, revision_number) VALUES ($1, $2, 1)`, revision, id)
	for i, protocol := range c.ports {
		mustExec(t, db, `INSERT INTO public.deployment_revision_ports (deployment_revision_id, position, port, protocol)
			VALUES ($1, $2, $3, $4)`, revision, i, 8000+i, protocol)
	}
	if c.model {
		mustExec(t, db, `INSERT INTO public.model_revisions (model_deployment_id, revision_number, deployment_revision_id, runtime_variant_id,
				model_vfolder_id, model_mount_destination, model_mount_permission)
			VALUES ($1, 1, $2, gen_random_uuid(), gen_random_uuid(), '/models', 'ro')`, id, revision)
	}
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('deployment', $1)`, id)
	return id
}

// frontendsOf is the frontends of the deployment as group:port of the backend.
func frontendsOf(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var out string
	if err := db.QueryRowContext(t.Context(), `SELECT coalesce(string_agg(g.name || ':' || coalesce(b.port::text, 'first'), ',' ORDER BY g.name), '')
		FROM public.ingress_backends b
		JOIN public.ingress_frontends f ON f.ingress_backend_id = b.id
		JOIN public.ingress_groups g ON g.id = f.ingress_group_id
		JOIN public.ingress_frontend_subdomains s ON s.ingress_frontend_id = f.id AND s.subdomain = f.subdomain
		JOIN public.ingress_frontend_ports p ON p.ingress_frontend_id = f.id AND p.port = f.port
		WHERE b.entity_type = 'deployment' AND b.entity_id = $1
			AND f.state = 'pending' AND f.url IS NULL AND f.port = 443 AND f.subdomain = replace(f.id::text, '-', '')`, id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Each deployment that is not terminating and has a route that can have an address gets one in
// the default group of its public setting.
func TestMigration0124DeploymentIngressFrontendsMigration(t *testing.T) {
	t.Parallel()
	db := openBefore(t, deploymentFrontendsStep)
	mustExec(t, db, `SET session_replication_role = replica`)
	chosen := 8001
	cases := []routeCase{
		{name: "public", open: true, ports: []string{"http"}, want: "default-public:first"},
		{name: "private", ports: []string{"preopen"}, want: "default-authenticated:first"},
		{name: "chosen", ports: []string{"tcp", "http"}, chosen: &chosen, want: "default-authenticated:8001"},
		{name: "a first port that is not HTTP", ports: []string{"tcp", "http"}},
		{name: "not HTTP", open: true, ports: []string{"vnc"}},
		{name: "no port"},
		{name: "a model with ports to fill", model: true, want: "default-authenticated:first"},
		{name: "a model that is not HTTP", model: true, ports: []string{"tcp"}},
		{name: "deploying", ports: []string{"http"}, target: true, want: "default-authenticated:first"},
		{name: "terminated", state: "terminated", desired: "terminated", ports: []string{"http"}},
		{name: "terminating", desired: "terminated", ports: []string{"http"}},
	}
	ids := make([]string, len(cases))
	for i, c := range cases {
		if c.state == "" {
			c.state = "ready"
		}
		if c.desired == "" {
			c.desired = "ready"
		}
		ids[i] = insertRoute(t, db, c)
	}
	mustExec(t, db, `SET session_replication_role = origin`)

	mustUpThrough(t, db, deploymentFrontendsStep)

	for i, c := range cases {
		if got := frontendsOf(t, db, ids[i]); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.name, got, c.want)
		}
	}
}
