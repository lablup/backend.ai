package migrate_test

import (
	"testing"
)

// The tests go through drop_reconcile_retries: it drops a table that worker_leases_and_retries creates.
const (
	workerTablesQuery = `SELECT count(*) FROM information_schema.tables
	WHERE table_schema = 'public' AND table_name = 'leases'`
	retriesTableQuery = `SELECT count(*) FROM information_schema.tables
	WHERE table_schema = 'public' AND table_name = 'reconcile_retries'`
)

func TestMigration0010WorkerTablesMigrationCreatesTheTables(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "drop_reconcile_retries")
	if n := count(t, db, workerTablesQuery); n != 1 {
		t.Fatalf("worker tables = %d, want 1", n)
	}
	if n := count(t, db, retriesTableQuery); n != 0 {
		t.Fatalf("reconcile_retries tables = %d, want 0", n)
	}
}

func TestMigration0010WorkerTablesMigrationKeepsTheExistingRows(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "worker_leases_and_retries")
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `INSERT INTO public.domains (name, state) VALUES ($1, 'ready')`, "worker-tables-probe"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, workerTablesQuery); n != 0 {
		t.Fatalf("worker tables before = %d, want 0", n)
	}
	mustUpThrough(t, db, "drop_reconcile_retries")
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
