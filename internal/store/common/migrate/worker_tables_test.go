package migrate_test

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

const (
	workerTablesQuery = `SELECT count(*) FROM information_schema.tables
	WHERE table_schema = 'public' AND table_name = 'leases'`
	retriesTableQuery = `SELECT count(*) FROM information_schema.tables
	WHERE table_schema = 'public' AND table_name = 'reconcile_retries'`
)

func upTo0007(t *testing.T) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	names := []string{
		"0001_initial_schema.sql", "0002_domain_lifecycle.sql", "0003_domain_drop_legacy_columns.sql",
		"0004_write_positions.sql", "0005_global_entities.sql", "0006_domain_state_requests.sql",
		"0007_transition_history_actor.sql",
	}
	for _, name := range names {
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}

func TestWorkerTablesMigrationCreatesTheTables(t *testing.T) {
	db := openEmpty(t)
	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, workerTablesQuery); n != 1 {
		t.Fatalf("worker tables = %d, want 1", n)
	}
	if n := count(t, db, retriesTableQuery); n != 0 {
		t.Fatalf("reconcile_retries tables = %d, want 0", n)
	}
}

func TestWorkerTablesMigrationKeepsTheExistingRows(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, upTo0007(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.domains (name, state) VALUES ($1, 'ready')`, "worker-tables-probe"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, workerTablesQuery); n != 0 {
		t.Fatalf("worker tables before = %d, want 0", n)
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, workerTablesQuery); n != 1 {
		t.Fatalf("worker tables after = %d, want 1", n)
	}
	if n := count(t, db, retriesTableQuery); n != 0 {
		t.Fatalf("reconcile_retries tables after = %d, want 0", n)
	}
	if n := count(t, db, `SELECT count(*) FROM public.domains WHERE name = 'worker-tables-probe'`); n != 1 {
		t.Fatalf("probe domain rows = %d, want 1", n)
	}
}
