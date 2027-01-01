package migrate_test

import (
	"database/sql"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

const dropAddressColumnsStep = "drop_deployment_address_columns"

// readFrontends is what a deployment is read with: the port of the backend, whether the group is
// public and the address of each frontend.
func readFrontends(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var out string
	if err := db.QueryRowContext(t.Context(), `SELECT coalesce(string_agg(concat_ws(' ', b.port, g.purpose, f.url), ',' ORDER BY f.id), '')
		FROM public.ingress_backends b
		JOIN public.ingress_frontends f ON f.ingress_backend_id = b.id
		JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
		WHERE b.entity_type = 'deployment' AND b.entity_id = $1`, id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func insertRoutes(t *testing.T, db *sql.DB, cases []routeCase) []string {
	t.Helper()
	mustExec(t, db, `SET session_replication_role = replica`)
	ids := make([]string, len(cases))
	for i, c := range cases {
		if c.state == "" {
			c.state = "ready"
		}
		if c.desired == "" {
			c.desired = "ready"
		}
		ids[i] = insertRoute(t, db, c)
		// 0134 needs the nodes of the project and the user of a deployment with a backend.
		mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id)
			SELECT 'project', project_id FROM public.deployments WHERE id = $1
			UNION ALL SELECT 'user', owner_id FROM public.deployments WHERE id = $1`, ids[i])
	}
	mustExec(t, db, `SET session_replication_role = origin`)
	return ids
}

func addressColumns(t *testing.T, db *sql.DB) int {
	t.Helper()
	return count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND table_name = 'deployments' AND column_name IN ('open_to_public', 'route_port', 'route_changed_at', 'url')`)
}

// The columns go away and the frontends of 0124 stay as they are. A public setting that 0124
// gave no frontend on purpose does not stop the run.
func TestMigration0135DropDeploymentAddressColumns(t *testing.T) {
	t.Parallel()
	pool := migrationtest.NewFrom(t, migrationFiles(t, deploymentFrontendsStep, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	chosen := 8001
	cases := []routeCase{
		{name: "public", open: true, ports: []string{"http"}},
		{name: "chosen", ports: []string{"tcp", "http"}, chosen: &chosen},
		{name: "public not HTTP", open: true, ports: []string{"tcp"}},
		{name: "public no port", open: true},
		{name: "public terminated", open: true, state: "terminated", desired: "terminated", ports: []string{"http"}},
	}
	ids := insertRoutes(t, db, cases)
	// The frontend of the second takes the same address below; that of the first does not.
	mustExec(t, db, `UPDATE public.deployments SET url = 'https://main' WHERE id = $1`, ids[0])
	mustExec(t, db, `UPDATE public.deployments SET url = 'https://web' WHERE id = $1`, ids[1])
	mustUpThrough(t, db, ingressGatewayNamesStep)
	mustExec(t, db, `UPDATE public.ingress_frontends SET url = 'https://web', state = 'applied'`)
	before := make([]string, len(ids))
	for i, id := range ids {
		before[i] = readFrontends(t, db, id)
	}

	var notices []string
	cfg := pool.Config().ConnConfig.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	noticed := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = noticed.Close() })
	mustUpThrough(t, noticed, dropAddressColumnsStep)

	want := "1 deployment addresses that no ingress frontend holds"
	if !slices.ContainsFunc(notices, func(n string) bool { return strings.Contains(n, want) }) {
		t.Errorf("no notice %q in %q", want, notices)
	}
	if n := addressColumns(t, db); n != 0 {
		t.Errorf("%d columns stay", n)
	}
	for i, id := range ids {
		if got := readFrontends(t, db, id); got != before[i] {
			t.Errorf("%s: frontends = %q, want %q", cases[i].name, got, before[i])
		}
	}
	if !slices.Contains(before, "public https://web") {
		t.Errorf("the public deployment has no public frontend: %q", before)
	}
}

// guideDeployments returns the ids the query of the upgrade guide for this file lists.
func guideDeployments(t *testing.T, db *sql.DB) []string {
	t.Helper()
	guide, err := os.ReadFile("../../../../migrations/docs/upgrade.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(guide), "For `0135`")
	if !found {
		t.Fatal("the guide has no part for the file")
	}
	_, rest, _ = strings.Cut(rest, "```sql\n")
	query, _, found := strings.Cut(rest, "```")
	if !found {
		t.Fatal("the guide has no query")
	}
	tx, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL search_path = public`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id, name string
		var open bool
		var port *int
		if err := rows.Scan(&id, &name, &open, &port); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// A public setting or a route port that no frontend holds, on a deployment 0124 would give one,
// stops the run and names the deployment. The query of the upgrade guide lists the same ones.
func TestMigration0135DropDeploymentAddressColumnsStopsOnAValueNoFrontendHolds(t *testing.T) {
	t.Parallel()
	db := openBefore(t, deploymentFrontendsStep)
	mustUpThrough(t, db, deploymentFrontendsStep)
	chosen := 8001
	cases := []routeCase{
		{name: "public", open: true, ports: []string{"http"}},
		{name: "chosen", ports: []string{"tcp", "http"}, chosen: &chosen},
		{name: "a public model with ports to fill", open: true, model: true},
		{name: "a public target revision", open: true, ports: []string{"http"}, target: true},
		{name: "private with nothing to keep", ports: []string{"http"}},
		{name: "public terminating", open: true, desired: "terminated", ports: []string{"http"}},
		{name: "public not HTTP", open: true, ports: []string{"tcp"}},
	}
	stops := []string{"public", "chosen", "a public model with ports to fill", "a public target revision"}
	ids := insertRoutes(t, db, cases)

	mustUpThrough(t, db, ingressesStep)
	listed := guideDeployments(t, db)
	for i, id := range ids {
		if got, want := slices.Contains(listed, id), slices.Contains(stops, cases[i].name); got != want {
			t.Errorf("%s: listed by the guide %v, want %v", cases[i].name, got, want)
		}
	}

	err := upThrough(t, db, dropAddressColumnsStep)
	if err == nil {
		t.Fatal("the run does not stop")
	}
	for i, id := range ids {
		if named, want := strings.Contains(err.Error(), id), slices.Contains(stops, cases[i].name); named != want {
			t.Errorf("%s: named %v, want %v: %v", cases[i].name, named, want, err)
		}
	}
	if n := addressColumns(t, db); n != 4 {
		t.Errorf("%d columns after the stop, want 4", n)
	}
}
