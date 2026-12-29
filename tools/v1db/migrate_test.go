package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// TestMigrate makes each v1 database, applies the migrations after 0001 and compares the rows with
// what their areas want and the schema with the one of an empty database.
func TestMigrate(t *testing.T) {
	t.Parallel()
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			pool := dbtest.NewEmpty(t)
			ctx := t.Context()
			url := dbtest.URL(t, pool)
			args := []string{"-schema", string(kind), "-database-url", url, "-schema-dir", "schema"}
			if err := run(ctx, args, io.Discard); err != nil {
				t.Fatal(err)
			}

			checkQuery(t, pool, "c4f8a1d27e63", "SELECT version_num FROM public.alembic_version")
			// The names alembic gives an upgraded database and a new install does not.
			wantNames := map[schemaKind]string{freshSchema: "0", upgradedSchema: "2"}
			checkQuery(t, pool, wantNames[kind], `SELECT count(*)::text FROM pg_catalog.pg_constraint
WHERE conname IN ('sharer_user_id', 'ck_permission_fields_ck_permission_fields_path')`)

			const countDomains = "SELECT count(*)::text FROM public.domains"
			before := describe(t, pool)
			var domains string
			if err := pool.QueryRow(ctx, countDomains).Scan(&domains); err != nil {
				t.Fatal(err)
			}
			if err := run(ctx, args, io.Discard); err == nil || !strings.Contains(err.Error(), "give an empty database") {
				t.Fatalf("run on a database with tables: %v, want a rejection", err)
			}
			checkLines(t, describe(t, pool), before)
			checkQuery(t, pool, domains, countDomains)

			db := stdlib.OpenDBFromPool(pool)
			t.Cleanup(func() { _ = db.Close() })
			if err := migrate.UpFS(ctx, db, after0001(t)); err != nil {
				t.Fatal(err)
			}
			for _, a := range areas() {
				for _, r := range a.rows {
					if r.only == "" || r.only == kind {
						checkRow(t, pool, a.name+": "+r.name, r)
					}
				}
			}
			checkLines(t, describe(t, pool), describe(t, dbtest.New(t)))
		})
	}
}

func TestLoadAddsTheRowsOfTheSchema(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dbtest.URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	ddl, err := readSchema(os.DirFS("schema"), upgradedSchema)
	if err != nil {
		t.Fatal(err)
	}
	only := func(name string, kind schemaKind) row {
		r := domainRow(name, nil, nil)
		r.only = kind
		return r
	}
	rows := []row{only("both", ""), only("new-install", freshSchema), only("from-26-4", upgradedSchema)}
	n, err := load(ctx, conn, target{schema: upgradedSchema, ddl: ddl, areas: []area{{name: "test", rows: rows}}})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	checkQuery(t, pool, "both,from-26-4", "SELECT string_agg(name, ',' ORDER BY name) FROM public.domains")
}

func TestLoadRollsBackOnAFailedRow(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dbtest.URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	ddl, err := readSchema(os.DirFS("schema"), freshSchema)
	if err != nil {
		t.Fatal(err)
	}
	rows := []row{domainRow("twice", nil, nil), domainRow("twice", nil, nil)}
	_, err = load(ctx, conn, target{schema: freshSchema, ddl: ddl, areas: []area{{name: "test", rows: rows}}})
	if err == nil || !strings.Contains(err.Error(), `"twice" of the area test`) {
		t.Fatalf("load: %v, want the failed row", err)
	}
	checkQuery(t, pool, "0", "SELECT count(*)::text FROM pg_catalog.pg_tables WHERE schemaname = 'public'")
}

func TestRunChecksTheFlags(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"no url":         {"-schema", "fresh"},
		"unknown schema": {"-schema", "old", "-database-url", "postgres://unused"},
	} {
		if err := run(t.Context(), args, io.Discard); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// after0001 is the migrations without 0001, which makes what a v1 database already has.
func after0001(t *testing.T) fs.FS {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, name := range names {
		if strings.HasPrefix(name, "0001_") {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}

func checkQuery(t *testing.T, pool *pgxpool.Pool, want, query string) {
	t.Helper()
	var got string
	if err := pool.QueryRow(t.Context(), query).Scan(&got); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	if got != want {
		t.Errorf("%s = %q, want %q", query, got, want)
	}
}

func checkRow(t *testing.T, pool *pgxpool.Pool, name string, r row) {
	t.Helper()
	for _, w := range r.want {
		keys := slices.Sorted(maps.Keys(w.key))
		conds := make([]string, len(keys))
		args := make([]any, len(keys))
		for i, c := range keys {
			conds[i] = fmt.Sprintf("%s = $%d", pgx.Identifier{c}.Sanitize(), i+1)
			args[i] = w.key[c]
		}
		from := fmt.Sprintf("FROM %s WHERE %s", pgx.Identifier{"public", w.table}.Sanitize(), strings.Join(conds, " AND "))
		var n int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) "+from, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wantN := 1
		if w.gone != "" {
			wantN = 0
		}
		if n != wantN {
			t.Errorf("%s: %d rows of %s with %v, want %d", name, n, w.table, w.key, wantN)
			continue
		}
		for _, c := range slices.Sorted(maps.Keys(w.values)) {
			value, err := json.Marshal(w.values[c])
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			column := fmt.Sprintf("coalesce(to_jsonb(%s), 'null')", pgx.Identifier{c}.Sanitize())
			query := fmt.Sprintf("SELECT %[1]s::text, %[1]s = $%d::jsonb %s", column, len(args)+1, from)
			var got string
			var same bool
			if err := pool.QueryRow(t.Context(), query, append(slices.Clone(args), string(value))...).Scan(&got, &same); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !same {
				t.Errorf("%s: %s.%s = %s, want %s", name, w.table, c, got, value)
			}
		}
	}
}

// describe is one line per column, constraint, index, enum and function of the public schema,
// without the alembic_version table. The order of the columns is left out: it differs between a new
// install of v1 and an upgraded one.
func describe(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
SELECT format('column %s.%s %s(%s) null=%s default=%s', table_name, column_name, udt_name,
    character_maximum_length, is_nullable, column_default)
FROM information_schema.columns WHERE table_schema = 'public' AND table_name <> 'alembic_version'
UNION ALL
SELECT format('constraint %s %s %s', conrelid::regclass, conname, pg_get_constraintdef(oid))
FROM pg_catalog.pg_constraint WHERE connamespace = 'public'::regnamespace
UNION ALL
SELECT indexdef FROM pg_catalog.pg_indexes WHERE schemaname = 'public' AND tablename <> 'alembic_version'
UNION ALL
SELECT format('enum %s %s', t.typname, string_agg(e.enumlabel, ',' ORDER BY e.enumsortorder))
FROM pg_catalog.pg_type t JOIN pg_catalog.pg_enum e ON e.enumtypid = t.oid
WHERE t.typnamespace = 'public'::regnamespace GROUP BY t.typname
UNION ALL
SELECT pg_get_functiondef(oid) FROM pg_catalog.pg_proc
WHERE pronamespace = 'public'::regnamespace AND prokind = 'f' AND NOT EXISTS (
    SELECT 1 FROM pg_catalog.pg_depend d WHERE d.objid = pg_proc.oid AND d.deptype = 'e')
ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

// checkLines reports the lines that only one of got and want has.
func checkLines(t *testing.T, got, want []string) {
	t.Helper()
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("only got: %s", line)
		}
	}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("only want: %s", line)
		}
	}
}
