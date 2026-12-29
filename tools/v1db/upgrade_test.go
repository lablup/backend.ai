package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
)

// TestMigrate runs the upgrade of each schema and also compares the schema with the one of an
// empty database. Then it changes a want to see the difference named.
func TestMigrate(t *testing.T) {
	t.Parallel()
	admin := dbtest.NewEmpty(t)
	empty := describe(t, dbtest.New(t))
	m, err := buildManager(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			o, err := parseUpgradeOptions([]string{"-schema-dir", "schema"})
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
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
				t.Fatal(err)
			}
			checkReport(t, out.String(), kind)
			checkQuery(t, admin, "0", fmt.Sprintf("SELECT count(*)::text FROM pg_catalog.pg_database WHERE datname = 'v1db_%s_%s'", u.id, kind))
		})
	}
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

// checkMigrated checks what the wants of the rows do not: the default ingress groups and the
// schema, against the one of an empty database.
func checkMigrated(t *testing.T, pool *pgxpool.Pool, empty []string) {
	t.Helper()
	// Every domain and project of v1 may use both default ingress groups.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.ingress_groups g
CROSS JOIN (SELECT 'domain' AS t, id FROM public.domains UNION ALL SELECT 'project', id FROM public.projects) e
LEFT JOIN public.entity_ingress_group_relations r ON r.ingress_group_id = g.id AND r.entity_type = e.t AND r.entity_id = e.id
WHERE r.entity_id IS NULL`)
	checkQuery(t, pool, "2", "SELECT count(*)::text FROM public.ingress_groups WHERE is_default")
	checkLines(t, describe(t, pool), empty)
}

func checkReport(t *testing.T, got string, kind schemaKind) {
	t.Helper()
	for _, want := range []string{
		"# schema " + string(kind), "0 differences",
		"logins: 11, 0 not as wanted", "totp\t200 second_factor_required", "result: passed",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the report:\n%s", want, got)
		}
	}
	for _, secret := range []string{testPassword, bcryptHash, pbkdf2Hash} {
		if strings.Contains(got, secret) {
			t.Error("the report holds a secret")
		}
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
	r.write(&b, ErrMismatch)
	for _, want := range []string{"want b", "a\t401\twant 200", "1 differences"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	if code := exitCode(errors.Join(ErrMismatch)); code != exitMismatch {
		t.Errorf("exit code = %d, want %d", code, exitMismatch)
	}
}

func TestTheURLOfADatabaseOfARun(t *testing.T) {
	t.Parallel()
	d := database{server: "postgres://u:p@127.0.0.1:1/postgres?sslmode=disable", name: "v1db_abc_fresh"}
	got, err := d.url()
	if err != nil || got != "postgres://u:p@127.0.0.1:1/v1db_abc_fresh?sslmode=disable" {
		t.Errorf("url = %q, %v", got, err)
	}
}
