package templatedb_test

import (
	"context"
	"crypto/rand"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

// A database that a process left before it finished is created again.
func TestEnsureReadOnlyReplacesAnUnfinishedDatabase(t *testing.T) {
	t.Parallel()
	adminURL := testdb.AdminURL(t)
	// The content, and so the name of the databases, is new in every run.
	files := fstest.MapFS{"0001_a.sql": {Data: []byte("-- +goose Up\n-- " + rand.Text() + "\nCREATE TABLE a (id int);\n")}}
	template, err := templatedb.Of(files)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := template.Name
	name := "ro_" + tmpl[len("tmpl_"):]

	admin, err := pgx.Connect(t.Context(), adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		defer func() { _ = admin.Close(ctx) }()
		for _, q := range []string{
			"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)",
			"ALTER DATABASE " + tmpl + " IS_TEMPLATE false",
			"DROP DATABASE " + tmpl,
		} {
			if _, err := admin.Exec(ctx, q); err != nil {
				t.Errorf("%s: %v", q, err)
			}
		}
	})
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}

	got, err := testdb.EnsureReadOnly(t.Context(), adminURL, template)
	if err != nil {
		t.Fatal(err)
	}
	if got != name {
		t.Fatalf("name = %s, want %s", got, name)
	}
	pool := testdb.Connect(t, adminURL, got, nil)
	if _, err := pool.Exec(t.Context(), "SELECT id FROM a"); err != nil {
		t.Errorf("the table of the migrations: %v", err)
	}
}

// Two worktrees whose migration files differ use one server: each takes a template of its own
// files, also while the other one is built.
func TestTemplatesOfDifferentMigrations(t *testing.T) {
	t.Parallel()
	// The content, and so the names of the templates, is new in every run.
	run := rand.Text()
	for own, other := range map[string]string{"a": "b", "b": "a"} {
		t.Run(own, func(t *testing.T) {
			t.Parallel()
			files := fstest.MapFS{"0001_a.sql": {Data: []byte("-- +goose Up\n-- " + run + "\nCREATE TABLE " + own + " (id int);\n")}}
			tmpl, err := templatedb.Of(files)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { dropTemplate(t, tmpl.Name) })
			pool := testdb.New(t, tmpl)
			var hasOwn, hasOther bool
			err = pool.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL, to_regclass($2) IS NOT NULL", own, other).Scan(&hasOwn, &hasOther)
			if err != nil {
				t.Fatal(err)
			}
			if !hasOwn || hasOther {
				t.Errorf("table %s: %t, table %s: %t; want the own table alone", own, hasOwn, other, hasOther)
			}
		})
	}
}

func dropTemplate(t *testing.T, name string) {
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, testdb.AdminURL(t))
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = admin.Close(ctx) }()
	for _, q := range []string{"ALTER DATABASE " + name + " IS_TEMPLATE false", "DROP DATABASE " + name} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}
