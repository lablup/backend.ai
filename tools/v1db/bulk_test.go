package main

import (
	"bytes"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
)

// TestBulkMigrate loads a small bulk size with more kernels than sessions, applies the migrations
// with a limit of 0 for a file and checks the rows, the report and the error.
func TestBulkMigrate(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	report := filepath.Join(t.TempDir(), "times", "report.txt")
	args := []string{
		"-schema", "upgraded", "-schema-dir", "schema", "-database-url", dbtest.URL(t, pool),
		"-bulk", "-bulk-users", "5", "-bulk-sessions", "20", "-bulk-kernels", "30", "-bulk-session-histories", "40",
		"-bulk-audit-logs", "50", "-bulk-vfolders", "7", "-migrate", "-max-file", "0s", "-report", report,
	}
	var out bytes.Buffer
	err := run(t.Context(), args, &out, time.Now())
	if !errors.Is(err, ErrOverLimit) || errors.Is(err, ErrMigrationFailed) || exitCode(err) != exitOverLimit {
		t.Fatalf("run: %v, want over a limit only", err)
	}
	for query, want := range map[string]string{
		"SELECT count(*)::text FROM public.users WHERE username LIKE 'bulk-%'":                          "5",
		"SELECT count(*)::text FROM public.sessions WHERE name LIKE 'bulk-%'":                           "20",
		"SELECT count(*)::text FROM public.kernels WHERE id::text LIKE '33520000-%'":                    "30",
		"SELECT count(*)::text FROM public.session_scheduling_history WHERE id::text LIKE '33520000-%'": "40",
		"SELECT count(*)::text FROM public.audit_logs WHERE id::text LIKE '33520000-%'":                 "50",
		"SELECT count(*)::text FROM public.vfolders WHERE name LIKE 'bulk-%'":                           "7",
	} {
		checkQuery(t, pool, want, query)
	}
	// A bulk folder is in the personal project of its user and, as a folder of v1, not in the
	// scope of the user.
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.entity_memberships e
JOIN public.virtual_entities o ON o.id = e.virtual_entity_id
JOIN public.virtual_entities m ON m.id = e.member_entity_id
WHERE o.entity_type = 'user' AND m.entity_type = 'vfolder' AND m.entity_id::text LIKE '33520000-%'`)
	checkQuery(t, pool, "7", `SELECT count(*)::text FROM public.entity_memberships e
JOIN public.virtual_entities o ON o.id = e.virtual_entity_id
JOIN public.virtual_entities m ON m.id = e.member_entity_id
WHERE o.entity_type = 'project' AND m.entity_type = 'vfolder' AND m.entity_id::text LIKE '33520000-%'`)
	// The mounts of the bulk kernels name folders that 0018 finds.
	checkQuery(t, pool, "true", "SELECT (count(*) > 0)::text FROM public.kernel_group_vfolder_mounts WHERE mount_destination = '/home/work/bulk'")
	// Every bulk audit log names a session and a user that were added.
	checkQuery(t, pool, "50", `SELECT count(*)::text FROM public.audit_logs a
JOIN public.sessions s ON s.id = a.entity_id JOIN public.users u ON u.id = a.triggered_by
WHERE a.id::text LIKE '33520000-%'`)
	kept, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), string(kept)) {
		t.Errorf("the output does not hold the report:\n%s", out.String())
	}
	for _, want := range []string{"total\t", "over the limit: 0018_sessions_kernels.sql took "} {
		if !strings.Contains(string(kept), want) {
			t.Errorf("no %q in the report:\n%s", want, kept)
		}
	}
}

func TestAFailedMigrationKeepsTheTimesSoFar(t *testing.T) {
	t.Parallel()
	file := func(sql string) *fstest.MapFile { return &fstest.MapFile{Data: []byte("-- +goose Up\n" + sql)} }
	db := stdlib.OpenDBFromPool(dbtest.NewEmpty(t))
	t.Cleanup(func() { _ = db.Close() })
	got := timeMigrations(t.Context(), db, fstest.MapFS{
		"0002_first.sql":  file("SELECT 1;"),
		"0003_broken.sql": file("SELECT broken;"),
		"0004_never.sql":  file("SELECT 1;"),
	})
	l := limits{total: time.Hour, file: time.Hour}
	if err := got.result(l); !errors.Is(err, ErrMigrationFailed) || exitCode(err) != exitMigrationFailed {
		t.Fatalf("result: %v, want a failed migration", err)
	}
	report := got.report(l)
	for _, want := range []string{"0002_first.sql\t", "failed: 0003_broken.sql after "} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q in the report:\n%s", want, report)
		}
	}
	if strings.Contains(report, "0004_never.sql") {
		t.Errorf("the report names a file that did not run:\n%s", report)
	}
}

func TestBulkAuditLogsAlone(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	args := []string{
		"-schema", "fresh", "-schema-dir", "schema", "-database-url", dbtest.URL(t, pool),
		"-bulk", "-bulk-users", "0", "-bulk-sessions", "0", "-bulk-kernels", "0", "-bulk-session-histories", "0",
		"-bulk-audit-logs", "3", "-bulk-vfolders", "0",
	}
	if err := run(t.Context(), args, io.Discard, time.Now()); err != nil {
		t.Fatal(err)
	}
	checkQuery(t, pool, "3", "SELECT count(*)::text FROM public.audit_logs WHERE id::text LIKE '33520000-%'")
	checkQuery(t, pool, "0", `SELECT count(*)::text FROM public.audit_logs
WHERE id::text LIKE '33520000-%' AND (entity_id IS NOT NULL OR triggered_by IS NOT NULL)`)
}

func TestAnErrorOfNoMigrationFileIsNotAFailedMigration(t *testing.T) {
	t.Parallel()
	got := timeMigrations(t.Context(), closedDB(dbtest.NewEmpty(t)), fstest.MapFS{"0002_first.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;")}})
	err := got.result(limits{total: time.Hour, file: time.Hour})
	if err == nil || errors.Is(err, ErrMigrationFailed) || exitCode(err) != exitFailed {
		t.Fatalf("result: %v, want another error", err)
	}
}

// closedDB is a database of pool that is closed, so it gives no connection.
func closedDB(pool *pgxpool.Pool) *sql.DB {
	db := stdlib.OpenDBFromPool(pool)
	defer func() { _ = db.Close() }()
	return db
}

func TestRunRejectsTheFlagsOfTheBulkSizeAndTheTimes(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"rows without bulk":        {"-bulk-users", "1"},
		"limit without migrate":    {"-max-file", "1s"},
		"report without migrate":   {"-report", "unused"},
		"negative rows":            {"-bulk", "-bulk-users", "-1"},
		"sessions without users":   {"-bulk", "-bulk-users", "0"},
		"kernels without sessions": {"-bulk", "-bulk-sessions", "0"},
	} {
		all := append([]string{"-schema", "fresh", "-database-url", "postgres://unused"}, args...)
		if err := run(t.Context(), all, io.Discard, time.Now()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for _, flag := range []string{"-max-file", "-max-total"} {
		base := []string{"-schema", "fresh", "-database-url", "postgres://unused", "-migrate", flag}
		if _, err := parseOptions(append(base, "-1s")); err == nil {
			t.Errorf("%s -1s: no error", flag)
		}
		if _, err := parseOptions(append(base, "0s")); err != nil {
			t.Errorf("%s 0s: %v", flag, err)
		}
	}
}
