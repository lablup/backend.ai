package migrate_test

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

const componentFrontendsStep = "component_ingress_frontends"

// componentSpecs is a database before the step with a deployment group to add components to.
type componentSpecs struct {
	t       *testing.T
	db      *sql.DB
	group   string
	notices *[]string
}

func openComponentSpecs(t *testing.T) componentSpecs {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, componentFrontendsStep, false))
	notices := new([]string)
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = db.Close() })
	// One connection for the session setting. The group names no project and no owner.
	db.SetMaxOpenConns(1)
	mustExec(t, db, `SET session_replication_role = replica`)
	group := queryID(t, db, `INSERT INTO public.deployment_groups (project_id, owner_id, name, state)
		VALUES (gen_random_uuid(), gen_random_uuid(), 'svc', 'ready') RETURNING id`)
	mustExec(t, db, `SET session_replication_role = origin`)
	return componentSpecs{t: t, db: db, group: group, notices: notices}
}

// add adds a waiting component.
func (c componentSpecs) add(name, spec string) string {
	c.t.Helper()
	return queryID(c.t, c.db, `INSERT INTO public.deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
		VALUES ($1, $2, 'deployment', gen_random_uuid(), $3, 'waiting') RETURNING id`, c.group, name, spec)
}

// deploymentPart is the Deployment and the Frontends of a converted component, the groups by
// their purpose.
func (c componentSpecs) deploymentPart(name string) string {
	c.t.Helper()
	return queryText(c.t, c.db, `SELECT concat_ws(' ', c.spec ->> 'Version',
			CASE WHEN c.spec -> 'Deployment' ?| ARRAY['OpenToPublic', 'RoutePort'] THEN 'old' END,
			c.spec -> 'Deployment' ->> 'Name',
			CASE jsonb_typeof(c.spec -> 'Deployment' -> 'Frontends')
				WHEN 'null' THEN 'unspecified'
				ELSE coalesce((SELECT string_agg(g.purpose || ':' || coalesce(f.value ->> 'TargetPort', 'first'), ',')
					FROM jsonb_array_elements(c.spec -> 'Deployment' -> 'Frontends') AS f
					JOIN public.ingress_gateway_groups g ON g.id = (f.value ->> 'GroupID')::uuid AND g.is_default), 'none')
			END)
		FROM public.deployment_group_components c WHERE c.name = '`+name+`'`)
}

// oldSpec is a stored value of version 1 with the fields of Deployment and the ports.
func oldSpec(deployment, ports string) string {
	return `{"Version":1,"Deployment":{"Name":"n"` + deployment + `},"Revision":{"Ports":` + ports + `}}`
}

// Each combination of the public setting and the route port becomes a list, an empty list or
// not specified.
func TestMigration0144ComponentFrontendsAreMadeFromThePublicSettingAndTheRoutePort(t *testing.T) {
	t.Parallel()
	c := openComponentSpecs(t)
	const http = `[{"Port":8000,"Protocol":"http"},{"Port":9000,"Protocol":"preopen"},{"Port":5432,"Protocol":"tcp"}]`
	cases := []struct{ name, deployment, ports, want string }{
		{"open-port", `,"OpenToPublic":true,"RoutePort":9000`, http, "public:9000"},
		{"open", `,"OpenToPublic":true,"RoutePort":null`, http, "public:first"},
		{"closed-port", `,"OpenToPublic":false,"RoutePort":8000`, http, "authenticated:8000"},
		{"closed", `,"OpenToPublic":false,"RoutePort":null`, http, "unspecified"},
		{"missing", ``, http, "unspecified"},
		{"null-open", `,"OpenToPublic":null,"RoutePort":9000`, http, "authenticated:9000"},
		{"closed-tcp", `,"OpenToPublic":false,"RoutePort":5432`, http, "none"},
		{"open-tcp", `,"OpenToPublic":true,"RoutePort":5432`, http, "none"},
		{"open-no-ports", `,"OpenToPublic":true`, `null`, "none"},
		{"closed-no-ports", `,"OpenToPublic":false`, `[]`, "unspecified"},
	}
	for _, tc := range cases {
		c.add(tc.name, oldSpec(tc.deployment, tc.ports))
	}

	mustUpThrough(t, c.db, componentFrontendsStep)

	for _, tc := range cases {
		if got, want := c.deploymentPart(tc.name), "2 n "+tc.want; got != want {
			t.Errorf("%s = %q, want %q", tc.name, got, want)
		}
	}
	for _, want := range []string{
		"4 deployment group components hold an ingress frontend of a default group",
		"3 deployment group components get no ingress frontend: their port is not HTTP",
	} {
		if !slices.Contains(*c.notices, want) {
			t.Errorf("notices = %q, want %q", *c.notices, want)
		}
	}
}

// With no default group of its setting a waiting component stops the file, which changes
// nothing, and applies once the group is the default. A component that is not waiting gets an
// empty list.
func TestMigration0144ComponentFrontendsWithNoDefaultGroup(t *testing.T) {
	t.Parallel()
	c := openComponentSpecs(t)
	mustExec(t, c.db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
	const http = `[{"Port":8000,"Protocol":"http"}]`
	open := c.add("open", oldSpec(`,"OpenToPublic":true`, http))
	closedPort := c.add("closed-port", oldSpec(`,"OpenToPublic":false,"RoutePort":8000`, http))
	closed := c.add("closed", oldSpec(`,"OpenToPublic":false`, http))
	for name, state := range map[string]string{"made": "created", "failed": "failed"} {
		c.add(name, oldSpec(`,"OpenToPublic":true`, http))
		mustExec(t, c.db, `UPDATE public.deployment_group_components SET state = $2 WHERE name = $1`, name, state)
	}
	const specs = `SELECT string_agg(spec::text, ',' ORDER BY name) FROM public.deployment_group_components`
	before := queryText(t, c.db, specs)

	err := upThrough(t, c.db, componentFrontendsStep)

	wantError(t, err, "no default ingress gateway group", open+" (public)", closedPort+" (authenticated)")
	if strings.Contains(err.Error(), closed) {
		t.Errorf("err = %v, names a component with no setting", err)
	}
	wantText(t, c.db, before, specs)

	mustExec(t, c.db, `UPDATE public.ingress_gateway_groups SET is_default = true
		WHERE name IN ('default-public', 'default-authenticated')`)
	mustUpThrough(t, c.db, componentFrontendsStep)

	for name, want := range map[string]string{
		"open": "2 n public:first", "closed-port": "2 n authenticated:8000", "closed": "2 n unspecified",
		"made": "2 n public:first", "failed": "2 n public:first",
	} {
		if got := c.deploymentPart(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// A component that is not waiting gets an empty list with no default group of its setting.
func TestMigration0144ComponentFrontendsOfMadeComponentsWithNoDefaultGroup(t *testing.T) {
	t.Parallel()
	c := openComponentSpecs(t)
	mustExec(t, c.db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
	c.add("made", oldSpec(`,"OpenToPublic":true`, `[{"Port":8000,"Protocol":"http"}]`))
	mustExec(t, c.db, `UPDATE public.deployment_group_components SET state = 'created'`)

	mustUpThrough(t, c.db, componentFrontendsStep)

	if got := c.deploymentPart("made"); got != "2 n none" {
		t.Errorf("made = %q", got)
	}
	const want = "1 deployment group components get no ingress frontend: there is no default group of their setting"
	if !slices.Contains(*c.notices, want) {
		t.Errorf("notices = %q, want %q", *c.notices, want)
	}
}

// A waiting component the worker no longer makes, of a failed group or of one that is to end,
// stops the file neither for a missing default group nor for its route port.
func TestMigration0144ComponentFrontendsOfWaitingComponentsOfAnInactiveGroup(t *testing.T) {
	t.Parallel()
	for name, group := range map[string]string{
		"failed": `state = 'failed'`,
		"to end": `desired_state = 'terminated'`,
		"ending": `state = 'terminating', desired_state = 'terminated'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := openComponentSpecs(t)
			mustExec(t, c.db, `UPDATE public.ingress_gateway_groups SET is_default = false`)
			const http = `[{"Port":8000,"Protocol":"http"}]`
			c.add("open", oldSpec(`,"OpenToPublic":true`, http))
			c.add("port", oldSpec(`,"RoutePort":9000`, http))
			mustExec(t, c.db, `UPDATE public.deployment_groups SET `+group)

			mustUpThrough(t, c.db, componentFrontendsStep)

			for _, component := range []string{"open", "port"} {
				if got := c.deploymentPart(component); got != "2 n none" {
					t.Errorf("%s = %q", component, got)
				}
			}
		})
	}
}

// A waiting component whose route port its revision does not have stops the file, which changes
// nothing, and applies once the value is corrected. A component that is not waiting, and one with
// no port, do not stop it.
func TestMigration0144ComponentFrontendsStopOnARoutePortOfNoRevision(t *testing.T) {
	t.Parallel()
	c := openComponentSpecs(t)
	const http = `[{"Port":8000,"Protocol":"http"}]`
	open := c.add("open", oldSpec(`,"OpenToPublic":true,"RoutePort":9000`, http))
	closed := c.add("closed", oldSpec(`,"RoutePort":9001`, http))
	c.add("made", oldSpec(`,"RoutePort":9000`, http))
	mustExec(t, c.db, `UPDATE public.deployment_group_components SET state = 'created' WHERE name = 'made'`)
	others := []string{c.add("empty", oldSpec(`,"RoutePort":9000`, `[]`)), c.add("null", oldSpec(`,"RoutePort":9000`, `null`))}
	const specs = `SELECT string_agg(spec::text, ',' ORDER BY name) FROM public.deployment_group_components`
	before := queryText(t, c.db, specs)

	err := upThrough(t, c.db, componentFrontendsStep)

	wantError(t, err, "not a port of their revision", open+" (port 9000)", closed+" (port 9001)")
	for _, id := range others {
		if strings.Contains(err.Error(), id) {
			t.Errorf("err = %v, names a component with no port", err)
		}
	}
	wantText(t, c.db, before, specs)

	mustExec(t, c.db, `UPDATE public.deployment_group_components
		SET spec = jsonb_set(spec, '{Deployment,RoutePort}', '8000') WHERE name IN ('open', 'closed')`)
	mustUpThrough(t, c.db, componentFrontendsStep)

	for name, want := range map[string]string{
		"open": "2 n public:8000", "closed": "2 n authenticated:8000", "made": "2 n authenticated:9000",
		"empty": "2 n none", "null": "2 n none",
	} {
		if got := c.deploymentPart(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// Stored values of another form stop the file, which changes nothing and names the components.
func TestMigration0144ComponentFrontendsStopOnAnotherForm(t *testing.T) {
	t.Parallel()
	for name, spec := range map[string]string{
		"not an object":        `[]`,
		"another version":      `{"Version":3,"Deployment":{},"Revision":{}}`,
		"no deployment":        `{"Version":1,"Revision":{}}`,
		"converted":            `{"Version":1,"Deployment":{"Frontends":[]},"Revision":{}}`,
		"open not a boolean":   oldSpec(`,"OpenToPublic":"true"`, `[]`),
		"port not a number":    oldSpec(`,"RoutePort":"9000"`, `[]`),
		"port out of range":    oldSpec(`,"RoutePort":70000`, `[]`),
		"port not an integer":  oldSpec(`,"RoutePort":80.5`, `[]`),
		"ports not an array":   oldSpec(``, `{}`),
		"port entry a number":  oldSpec(``, `[8000]`),
		"entry port a string":  oldSpec(``, `[{"Port":"a","Protocol":"http"}]`),
		"entry port missing":   oldSpec(``, `[{"Protocol":"http"}]`),
		"entry port not whole": oldSpec(``, `[{"Port":80.5,"Protocol":"http"}]`),
		"entry port too large": oldSpec(``, `[{"Port":3000000000,"Protocol":"http"}]`),
		"entry protocol":       oldSpec(``, `[{"Port":8000,"Protocol":1}]`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := openComponentSpecs(t)
			good := c.add("good", oldSpec(`,"OpenToPublic":true`, `[]`))
			bad := c.add("bad", spec)

			err := upThrough(t, c.db, componentFrontendsStep)

			wantError(t, err, "cannot be converted", bad)
			if strings.Contains(err.Error(), good) {
				t.Errorf("err = %v, names a component that converts", err)
			}
			wantText(t, c.db, "true", `SELECT spec -> 'Deployment' ->> 'OpenToPublic' FROM public.deployment_group_components WHERE name = 'good'`)

			mustExec(t, c.db, `UPDATE public.deployment_group_components SET spec = $1 WHERE name = 'bad'`, oldSpec(``, `[]`))
			mustUpThrough(t, c.db, componentFrontendsStep)
		})
	}
}
