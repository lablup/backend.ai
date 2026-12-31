package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
)

// TestMigrate runs the upgrade of each schema and also compares the schema with the one of an
// empty database. Then it changes a want to see the difference named.
func TestMigrate(t *testing.T) {
	t.Parallel()
	admin := dbtest.NewEmpty(t)
	empty := describe(t, migrationtest.New(t))
	m, err := buildManager(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			report := filepath.Join(t.TempDir(), "report.txt")
			o, err := parseUpgradeOptions([]string{"-schema-dir", "schema", "-report", report, "-max-file", "10m", "-max-total", "10m"})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			var out bytes.Buffer
			u := upgrader{
				options: o, server: dbtest.URL(t, admin), id: admin.Config().ConnConfig.Database[len("test_"):],
				kinds: []schemaKind{kind}, manager: m, areas: areas(), now: now, out: &out,
			}
			u.loaded = func(_ schemaKind, pool *pgxpool.Pool) { checkLoaded(t, pool, kind) }
			u.checked = func(_ schemaKind, pool *pgxpool.Pool) {
				checkRejected(t, pool, kind, now)
				checkMigrated(t, pool, empty)
				if kind == freshSchema {
					checkNamed(t, pool, now)
				}
			}
			if err := u.run(t.Context()); err != nil {
				t.Fatalf("%v\n%s", err, printable(out.String()))
			}
			checkReport(t, report, kind)
			checkQuery(t, admin, "0", fmt.Sprintf("SELECT count(*)::text FROM pg_catalog.pg_database WHERE datname = 'v1db_%s_%s'", u.id, kind))
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		t.Parallel()
		checkUnreachable(t, m)
	})
	t.Run("refused user", func(t *testing.T) {
		t.Parallel()
		checkRefusedUser(t, dbtest.URL(t, admin))
	})
	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		checkCanceled(t, admin, m)
	})
}

// checkUnreachable checks that a migration command that cannot connect fails as a migration, also
// when its times cannot be read either.
func checkUnreachable(t *testing.T, m manager) {
	t.Helper()
	const server = "postgres://u:made-up@127.0.0.1:1/made-db?sslmode=disable"
	pool, err := pgxpool.New(t.Context(), server)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	u := upgrader{manager: m, out: io.Discard}
	err = u.migrate(t.Context(), pool, server, &schemaReport{kind: freshSchema})
	if !errors.Is(err, ErrMigrationFailed) {
		t.Errorf("migrate: %v, want ErrMigrationFailed", hideError(err, server))
	}
}

// checkRefusedUser checks that the error of a login that PostgreSQL refuses keeps its cause and
// not the user.
func checkRefusedUser(t *testing.T, server string) {
	t.Helper()
	u, err := url.Parse(server)
	if err != nil {
		t.Fatal("the URL of the test database cannot be read")
	}
	u.User = url.UserPassword("made-user", "made-up-wrong")
	conn, err := pgx.Connect(t.Context(), u.String())
	if err == nil {
		defer func() { _ = conn.Close(t.Context()) }()
		t.Fatal("a user that does not exist connected")
	}
	got := hideServer(err.Error(), u.String())
	if strings.Contains(got, "made-u") || !strings.Contains(got, "SQLSTATE 28") {
		t.Errorf("hideServer = %q, want the SQLSTATE and no user", got)
	}
}

// checkCanceled interrupts a run after the logins of the first schema and checks that the run fails
// for the schema it left out and drops its database.
func checkCanceled(t *testing.T, admin *pgxpool.Pool, m manager) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out bytes.Buffer
	o, err := parseUpgradeOptions([]string{"-schema-dir", "schema", "-report", filepath.Join(t.TempDir(), "report.txt")})
	if err != nil {
		t.Fatal(err)
	}
	u := upgrader{
		options: o, server: dbtest.URL(t, admin), id: admin.Config().ConnConfig.Database[len("test_"):] + "c",
		kinds: []schemaKind{freshSchema, upgradedSchema}, manager: m, areas: areas(), now: time.Now(), out: &out,
	}
	u.checked = func(schemaKind, *pgxpool.Pool) { defer cancel() }
	err = u.run(ctx)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "upgraded was not run") {
		t.Fatalf("run: %v, want upgraded left out by the interrupt\n%s", err, printable(out.String()))
	}
	if !strings.Contains(out.String(), "result: failed") {
		t.Errorf("the report does not say failed:\n%s", printable(out.String()))
	}
	checkQuery(t, admin, "0", fmt.Sprintf("SELECT count(*)::text FROM pg_catalog.pg_database WHERE datname LIKE 'v1db\\_%s\\_%%'", u.id))
}

// printable is report, or a note in place of a report that holds a secret.
func printable(report string) string {
	if holdsSecret(report) {
		return "the report holds a secret and is not printed"
	}
	return report
}

func holdsSecret(report string) bool {
	secrets := []string{testPassword, bcryptHash, sha256Hash, sha3Hash, pbkdf2Hash, pbkdf2S3Hash}
	return slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(report, s) })
}

// checkLoaded checks the v1 database before the migrations.
func checkLoaded(t *testing.T, pool *pgxpool.Pool, kind schemaKind) {
	t.Helper()
	checkQuery(t, pool, "c4f8a1d27e63", "SELECT version_num FROM public.alembic_version")
	// The names alembic gives an upgraded database and a new install does not.
	wantNames := map[schemaKind]string{freshSchema: "0", upgradedSchema: "2"}
	checkQuery(t, pool, wantNames[kind], `SELECT count(*)::text FROM pg_catalog.pg_constraint
WHERE conname IN ('sharer_user_id', 'ck_permission_fields_ck_permission_fields_path')`)
}

// checkMigrated checks what the wants of the rows do not: the default ingress gateway groups and the
// schema, against the one of an empty database.
func checkMigrated(t *testing.T, pool *pgxpool.Pool, empty []string) {
	t.Helper()
	// Every domain and project of v1 may use both default ingress gateway groups.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.ingress_gateway_groups g
CROSS JOIN (SELECT 'domain' AS t, id FROM public.domains UNION ALL SELECT 'project', id FROM public.projects) e
LEFT JOIN public.entity_ingress_gateway_group_relations r ON r.ingress_gateway_group_id = g.id AND r.entity_type = e.t AND r.entity_id = e.id
WHERE r.entity_id IS NULL`)
	checkQuery(t, pool, "2", "SELECT count(*)::text FROM public.ingress_gateway_groups WHERE is_default")
	// The built-in preset of v1 and its roles read ingress gateways, as those of a new install.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.role_presets p
WHERE p.scope_id IS NULL AND p.name IN ('domain_admin', 'project_admin', 'project_member') AND (
	NOT EXISTS (SELECT FROM public.role_permission_presets x WHERE x.role_preset_id = p.id AND x.entity_type = 'ingress_gateway' AND x.permission = 1)
	OR EXISTS (SELECT FROM public.roles r WHERE r.role_preset_id = p.id
		AND NOT EXISTS (SELECT FROM public.permissions x WHERE x.role_id = r.id AND x.entity_type = 'ingress_gateway' AND x.permission = 1)))`)
	// Each deployment of v1 with a revision that is not terminating has one ingress frontend, in the
	// default group of its public setting, waiting for the worker.
	checkQuery(t, pool, "", `SELECT coalesce(string_agg(concat_ws(' ', d.id, d.state, d.desired_state, d.tags), ', ' ORDER BY d.id), '')
FROM public.deployments d
WHERE (SELECT coalesce(string_agg(g.purpose || ':' || f.state, ','), '')
	FROM public.ingress_backends b
	JOIN public.ingress_frontends f ON f.ingress_id = b.ingress_id
	JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
	WHERE b.entity_type = 'deployment' AND b.entity_id = d.id)
	<> CASE WHEN d.state = 'terminated' OR d.desired_state = 'terminated' OR (d.target_revision_id IS NULL AND NOT EXISTS (
			SELECT FROM public.replica_groups r WHERE r.id = d.primary_replica_group_id AND r.current_revision_id IS NOT NULL)) THEN ''
		-- The one public deployment of v1 is the one tagged made-up-tag.
		WHEN 'made-up-tag' = ANY(d.tags) THEN 'public:pending' ELSE 'authenticated:pending' END`)
	// Each ingress backend has its own ingress of the same target, with a node.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.ingress_backends b
FULL JOIN public.ingresses i ON i.id = b.ingress_id AND i.entity_type = b.entity_type AND i.entity_id = b.entity_id
LEFT JOIN public.virtual_entities v ON v.entity_type = 'ingress' AND v.entity_id = i.id
WHERE b.id IS NULL OR i.id IS NULL OR v.id IS NULL`)
	// Each ingress frontend refers to the ingress of a backend.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.ingress_frontends f
LEFT JOIN public.ingress_backends b ON b.ingress_id = f.ingress_id
WHERE b.id IS NULL`)
	// The project and the user of the deployment own and govern its ingress.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.ingresses i
JOIN public.deployments d ON d.id = i.entity_id
JOIN public.virtual_entities n ON n.entity_type = 'ingress' AND n.entity_id = i.id
CROSS JOIN LATERAL (VALUES ('project', d.project_id), ('user', d.owner_id)) AS h (entity_type, entity_id)
WHERE NOT EXISTS (SELECT FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.virtual_entity_id
		WHERE m.member_entity_id = n.id AND v.entity_type = h.entity_type AND v.entity_id = h.entity_id)
	OR NOT EXISTS (SELECT FROM public.scope_bindings s JOIN public.virtual_entities v ON v.id = s.scope_entity_id
		WHERE s.virtual_entity_id = n.id AND v.entity_type = h.entity_type AND v.entity_id = h.entity_id)`)
	checkLines(t, describe(t, pool), empty)
}

func checkReport(t *testing.T, name string, kind schemaKind) {
	t.Helper()
	kept, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# schema " + string(kind), "0018_sessions_kernels.sql\t", "0 differences",
		"logins: 11, 0 not as wanted", "totp\t200 second_factor_required", "result: passed",
	} {
		if !strings.Contains(string(kept), want) {
			t.Errorf("no %q in the report:\n%s", want, printable(string(kept)))
		}
	}
	if holdsSecret(string(kept)) {
		t.Error("the report holds a secret")
	}
}

// checkRejected checks that the tool leaves a database with tables as it is.
func checkRejected(t *testing.T, pool *pgxpool.Pool, kind schemaKind, now time.Time) {
	t.Helper()
	const countDomains = "SELECT count(*)::text FROM public.domains"
	before := describe(t, pool)
	var domains string
	if err := pool.QueryRow(t.Context(), countDomains).Scan(&domains); err != nil {
		t.Fatal(err)
	}
	args := []string{"-schema", string(kind), "-database-url", pool.Config().ConnString(), "-schema-dir", "schema"}
	if err := run(t.Context(), args, io.Discard, now); err == nil || !strings.Contains(err.Error(), "give an empty database") {
		t.Fatalf("run on a database with tables: %v, want a rejection", err)
	}
	checkLines(t, describe(t, pool), before)
	checkQuery(t, pool, domains, countDomains)
}

// checkNamed changes one want of a value and one of a secret and checks that the difference names
// the area, the row, the table and both values, and hides the secret.
func checkNamed(t *testing.T, pool *pgxpool.Pool, now time.Time) {
	t.Helper()
	changed := userArea()
	i := slices.IndexFunc(changed.rows, func(r row) bool { return r.name == "bcrypt" })
	w := changed.rows[i].want[0]
	w.values = maps.Clone(w.values)
	w.values["username"], w.values["password"] = "made-up-name", "made-up-hash"
	changed.rows[i].want = []want{w}
	_, got := checkValues(t.Context(), pool, target{schema: freshSchema, areas: []area{changed}, now: now})
	text := strings.Join(got, "\n")
	for _, line := range []string{
		`users: bcrypt: users.username = "bcrypt", want made-up-name`,
		"users: bcrypt: users.password = <hidden>, want <hidden>",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("no %q in:\n%s", line, text)
		}
	}
}

func TestUpgradeFailsOnADifference(t *testing.T) {
	t.Parallel()
	r := schemaReport{
		kind: freshSchema, mismatches: []string{"users: a: users.username = \"a\", want b"},
		logins: []loginResult{{want: loginCase{user: "a", status: 200}, got: loginCase{user: "a", status: 401}}},
	}
	var b strings.Builder
	r.write(&b, limits{}, ErrMismatch)
	for _, want := range []string{"want b", "a\t401\twant 200", "1 differences"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	if code := exitCode(errors.Join(ErrMismatch)); code != exitMismatch {
		t.Errorf("exit code = %d, want %d", code, exitMismatch)
	}
}

func TestTheNamesOfARun(t *testing.T) {
	t.Parallel()
	d := database{server: "postgres://u:p@127.0.0.1:1/postgres?dbname=other&database=other&sslmode=disable", name: "v1db_abc_fresh"}
	got, err := d.url()
	if err != nil || got != "postgres://u:p@127.0.0.1:1/v1db_abc_fresh?sslmode=disable" {
		t.Errorf("url = %q, %v", got, err)
	}
	for _, server := range []string{
		"postgres://u:made%zzup@127.0.0.1:1/postgres",
		"postgres://u:made/up@127.0.0.1:1/postgres",
		"postgres://u:/made@h/db",
		"postgres://u:12/made@h/db",
		"postgres://u:12?made@h/db",
		"postgres://u:12#made@h/db",
		"host=127.0.0.1 password=made-up",
	} {
		_, err := database{server: server, name: "v1db_abc_fresh"}.url()
		if !errors.Is(err, ErrDatabaseURL) || strings.Contains(err.Error(), "made") {
			t.Errorf("url of an unreadable server: %v, want ErrDatabaseURL with no part of it", err)
		}
	}
}

func TestExitCode(t *testing.T) {
	t.Parallel()
	over := fmt.Errorf("upgraded: %w", errors.Join(fmt.Errorf("%w: 0018.sql took 2m", ErrOverLimit)))
	other := errors.New("drop the database")
	for _, tt := range []struct {
		name string
		err  error
		want int
	}{
		{"over the limit in both", errors.Join(over, over), exitOverLimit},
		{"hidden", hideError(errors.Join(over), ""), exitOverLimit},
		{"over the limit and another error", errors.Join(over, other), exitFailed},
		{"over the limit and a failed removal", errors.Join(errors.Join(over, other)), exitFailed},
		{"over the limit and a mismatch", errors.Join(over, ErrMismatch), exitMismatch},
		{"over the limit and a failed migration", errors.Join(over, ErrMigrationFailed), exitMigrationFailed},
	} {
		if got := exitCode(tt.err); got != tt.want {
			t.Errorf("%s: exit code = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestFailedFile(t *testing.T) {
	t.Parallel()
	names := []string{"0002_a.sql", "0003_b.sql", "0004_c.sql"}
	for _, tt := range []struct {
		applied       int
		message, want string
	}{
		{0, "migrate: create the migration lock: timeout", unknownFile},
		{0, "migrate: apply migrations: partial migration error (type:sql,version:2): x", "0002_a.sql"},
		{1, "migrate: apply migrations: partial migration error (type:sql,version:4): x", "0004_c.sql"},
		{1, "signal: killed", "0003_b.sql"},
	} {
		if got := failedFile(names, tt.applied, tt.message); got != tt.want {
			t.Errorf("failedFile(%d, %q) = %q, want %q", tt.applied, tt.message, got, tt.want)
		}
	}
}

func TestTheReportOfARunThatDidNotStart(t *testing.T) {
	t.Parallel()
	report := filepath.Join(t.TempDir(), "report.txt")
	if err := os.WriteFile(report, []byte("result: passed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The context is done from the start.
	ctx, cancel := context.WithDeadline(t.Context(), time.Time{})
	defer cancel()
	if err := runUpgrade(ctx, []string{"-report", report}, io.Discard, time.Now()); err == nil {
		t.Fatal("an interrupted run succeeded")
	}
	kept, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(kept); !strings.Contains(got, "result: failed") || strings.Contains(got, "passed") {
		t.Errorf("report = %q", got)
	}
	var out strings.Builder
	if err := runUpgrade(t.Context(), []string{"-report", t.TempDir()}, &out, time.Now()); err == nil || out.Len() > 0 {
		t.Errorf("a report that cannot be written: %v, printed %q", err, out.String())
	}
}
