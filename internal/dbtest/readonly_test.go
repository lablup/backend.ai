package dbtest

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

// readOnlyViolation is the SQLSTATE read_only_sql_transaction.
const readOnlyViolation = "25006"

func TestReadOnlyRejectsAWrite(t *testing.T) {
	t.Parallel()
	pool := ReadOnly(t)
	// A connection without the settings of the pool is read-only too.
	conn, err := pgx.Connect(t.Context(), URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	writers := map[string]interface {
		Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	}{"the pool": pool, "another connection": conn}
	for name, w := range writers {
		_, err := w.Exec(t.Context(), "INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('x', 'count')")
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != readOnlyViolation {
			t.Errorf("insert through %s: error = %v, want SQLSTATE %s", name, err, readOnlyViolation)
		}
	}
}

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
