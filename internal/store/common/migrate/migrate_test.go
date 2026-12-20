package migrate_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3/lock"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

func openEmpty(t *testing.T) *sql.DB {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openFrom opens a new database with the migrations of files applied, copied from a template.
func openFrom(t *testing.T, files fs.FS) *sql.DB {
	t.Helper()
	pool := dbtest.NewFrom(t, files)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openThrough returns a database with the migrations applied through the file that ends with
// _<name>.sql, copied from a template. A test of a migration that needs nothing before it opens the
// database through that migration and does not apply it again.
func openThrough(t *testing.T, name string) *sql.DB {
	t.Helper()
	return openFrom(t, migrationFiles(t, name, true))
}

// openBefore is openThrough for the migrations before the file that ends with _<name>.sql.
func openBefore(t *testing.T, name string) *sql.DB {
	t.Helper()
	return openFrom(t, migrationFiles(t, name, false))
}

// openSeeded returns a database copied from a template that holds the migrations before the file
// <start>, the rows of seed, and the migrations before the file <advance>. The seed is in the shape
// before <start>; a test then adds its rows and applies the migrations from <advance> on, so it
// does not apply the ones between again.
func openSeeded(t *testing.T, start, seed, advance string) *sql.DB {
	t.Helper()
	pool := dbtest.NewSeeded(t, migrationFiles(t, start, false), seed, migrationFiles(t, advance, false))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestUpAppliesEmbeddedMigrations(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1 AND is_applied").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("goose_db_version rows for version 1 = %d, want 1", n)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM public.domains").Scan(&n); err != nil {
		t.Fatalf("domains table is missing: %v", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT public.uuid_generate_v7()::text").Scan(new(string)); err != nil {
		t.Fatalf("uuid_generate_v7 is missing: %v", err)
	}
}

// TestEveryMigrationAppliesToRowsOfSeveralAreas applies every migration to a database of main that
// holds the rows of the session, storage, artifact and registry tests. The tests of one area stop
// at its last migration, so this test checks that those rows pass the migrations after it.
func TestEveryMigrationAppliesToRowsOfSeveralAreas(t *testing.T) {
	t.Parallel()
	db := dbBefore(t)
	mustExec(t, db, seedMainOthers+volumeRows+storageRows+registryRows+artifactRows)
	// The vfolders of the session seed are on the host `local` and a user's, who has no personal
	// project, and its replica has a status of the session area only. The storage migrations need a
	// host of the volume of volumeRows (`local:vol1`) and the personal project of the user, and the
	// deployment migration a status it knows.
	const personal1, personal2 = "0192a1b2-0000-7000-8000-0000000007f1", "0192a1b2-0000-7000-8000-0000000007f2"
	mustExec(t, db, `INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, creator_id) VALUES
			('`+personal1+`', 'u1', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '`+sUser+`'),
			('`+personal2+`', 'u2', 'd1', 'personal', 'pp', '{}', '{}', ''::bytea, '`+sUser2+`');
		INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', '`+personal1+`'), ('project', '`+personal2+`');
		UPDATE public.vfolders SET host = 'local:vol1' WHERE host = 'local';
		UPDATE public.vfolders SET "group" = '`+personal1+`' WHERE ownership_type = 'user' AND "user" = '`+sUser+`';
		UPDATE public.vfolders SET "group" = '`+personal2+`' WHERE ownership_type = 'user' AND "user" = '`+sUser2+`';
		UPDATE public.replicas SET status = 'terminated', traffic_status = 'inactive'`)
	insertMainRegistry(t, db, mainRegistry{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("stable")})
	insertMainRegistry(t, db, mainRegistry{name: "cr.backend.ai", typ: "harbor2", url: "https://cr.backend.ai", project: ptr("community")})

	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		query string
		want  int
	}{
		"sessions":                {`SELECT count(*) FROM public.sessions`, 6},
		"artifacts":               {`SELECT count(*) FROM public.artifacts`, 2},
		"artifact registries":     {`SELECT count(*) FROM public.artifact_registries`, 2},
		"artifact storages":       {`SELECT count(*) FROM public.artifact_storages`, 4},
		"container registry rows": {`SELECT count(*) FROM public.container_registry_namespaces WHERE namespace IN ('stable', 'community')`, 2},
	} {
		if n := count(t, db, c.query); n != c.want {
			t.Errorf("%s = %d, want %d", name, n, c.want)
		}
	}
}

// TestUpIsIdempotent applies two files twice: the files of the first Up are the ones the second
// finds applied, whatever their number.
func TestUpIsIdempotent(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	files := twoMigrations(t, fixedSecond)

	for range 2 {
		if err := migrate.UpFS(ctx, db, files); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []int{1, 2} {
		if n := count(t, db, fmt.Sprintf("SELECT count(*) FROM public.goose_db_version WHERE version_id = %d", version)); n != 1 {
			t.Fatalf("version %d recorded %d times, want 1", version, n)
		}
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	before, err := migrate.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) == 0 || before[0].Version != 1 || before[0].Applied {
		t.Fatalf("status before Up = %+v, want version 1 not applied", before)
	}

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	after, err := migrate.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if !after[0].Applied || after[0].AppliedAt.IsZero() {
		t.Fatalf("status after Up = %+v, want version 1 applied", after)
	}
}

const failingSecond = `-- +goose Up
CREATE TABLE public.partial_probe (id integer);
INSERT INTO public.no_such_table (id) VALUES (1);
`

const fixedSecond = `-- +goose Up
CREATE TABLE public.partial_probe (id integer);
`

func twoMigrations(t *testing.T, second string) fs.FS {
	t.Helper()
	first, err := fs.ReadFile(migrations.Files, "0001_initial_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{
		"0001_initial_schema.sql": {Data: first},
		"0002_probe.sql":          {Data: []byte(second)},
	}
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpFailingMigrationLeavesNothingApplied(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.UpFS(ctx, db, twoMigrations(t, failingSecond)); err == nil {
		t.Fatal("Up returned nil for a failing migration")
	}

	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 1 AND is_applied"); n != 1 {
		t.Fatalf("version 1 rows = %d, want 1", n)
	}
	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 2"); n != 0 {
		t.Fatalf("version 2 rows = %d, want 0", n)
	}
	if n := count(t, db, "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = 'public' AND tablename = 'partial_probe'"); n != 0 {
		t.Fatalf("partial_probe tables = %d, want 0", n)
	}
}

func TestUpAppliesFixedMigrationAfterFailure(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()

	if err := migrate.UpFS(ctx, db, twoMigrations(t, failingSecond)); err == nil {
		t.Fatal("Up returned nil for a failing migration")
	}
	if err := migrate.UpFS(ctx, db, twoMigrations(t, fixedSecond)); err != nil {
		t.Fatal(err)
	}

	if n := count(t, db, "SELECT count(*) FROM public.goose_db_version WHERE version_id = 2 AND is_applied"); n != 1 {
		t.Fatalf("version 2 rows = %d, want 1", n)
	}
	if n := count(t, db, "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = 'public' AND tablename = 'partial_probe'"); n != 1 {
		t.Fatalf("partial_probe tables = %d, want 1", n)
	}
}

func TestUpAppliedFailsWhenTheLockStaysHeldPastTheWait(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		t.Fatal(err)
	}
	holder, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close() }()
	if err := locker.SessionLock(ctx, holder); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.UpApplied(ctx, db, time.Second); err == nil {
		t.Fatal("UpApplied returned while another session held the lock, want an error after the wait")
	}
	if err := locker.SessionUnlock(ctx, holder); err != nil {
		t.Fatal(err)
	}
	applied, err := migrate.UpApplied(ctx, db, time.Second)
	if err != nil || len(applied) == 0 {
		t.Fatalf("UpApplied after the release = %v, %v; want the migrations applied", applied, err)
	}
}
