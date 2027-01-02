package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan"
	scanstoretest "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan/containerregistrynamespacescanstoretest"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespacescan"
)

func storeScanState(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (string, string) {
	t.Helper()
	var s, c string
	if err := pool.QueryRow(t.Context(), `SELECT state, COALESCE(cursor, '<null>') FROM container_registry_namespace_scans WHERE id = $1`, id).Scan(&s, &c); err != nil {
		t.Fatal(err)
	}
	return s, c
}

// driveStoreScan runs the Steps and the Action of the Machine once each, in the order a scan needs, as
// the reconcile loop does: candidates, current rows, apply.
func driveStoreScan(t *testing.T, ctx context.Context, m *scanmachine.Machine) {
	t.Helper()
	runtime := func(ids []entity.RuntimeID) []scanmachine.Row {
		rows, err := m.Current(ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	steps := m.Steps()
	for _, i := range []int{0} {
		ids, err := steps[i].Candidates(ctx, reconcile.Backoff{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		if rows := runtime(ids); len(rows) > 0 {
			if _, err := steps[i].Apply(ctx, rows); err != nil {
				t.Fatal(err)
			}
		}
	}
	act := m.Actions()[0]
	ids, err := act.Candidates(ctx, reconcile.Backoff{Base: time.Millisecond, Max: time.Millisecond}, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	if rows := runtime(ids); len(rows) > 0 {
		if _, err := act.Apply(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range []int{1, 2} {
		ids, err := steps[i].Candidates(ctx, reconcile.Backoff{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		if rows := runtime(ids); len(rows) > 0 {
			if _, err := steps[i].Apply(ctx, rows); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func newStoreScanMachine(t *testing.T, pool *pgxpool.Pool, c registryclient.Scanner) *scanmachine.Machine {
	t.Helper()
	store, err := workerscan.New(pool, scanstoretest.Secrets(t))
	if err != nil {
		t.Fatal(err)
	}
	m, err := scanmachine.New(store, c, scanmachine.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAScanReadsEveryPageAndSucceeds(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := scanstoretest.New(t, pool)
	scan, namespace, server := f.Scan, f.Namespace, f.Server
	fake := registryclient.NewFake()
	img := func(repo, tag string) registryclient.Image {
		return registryclient.Image{Repository: repo, Tag: tag, Architecture: "x86_64", ConfigDigest: "sha256:" + tail(), SizeBytes: 100, Labels: map[string]string{"k": "v"}}
	}
	fake.QueuePages(server, "",
		registryclient.Page{Images: []registryclient.Image{img("python", "3.12"), img("python", "3.13")}, Skipped: 1, Next: "p2"},
		registryclient.Page{Images: []registryclient.Image{img("node", "22")}, Failed: 1},
	)
	m := newStoreScanMachine(t, pool, fake)
	for range 4 {
		driveStoreScan(t, ctx, m)
	}
	if s, c := storeScanState(t, pool, scan); s != "succeeded" || c != "" {
		t.Fatalf("state = %s, cursor = %q, want succeeded and the empty cursor", s, c)
	}
	var scanned, skipped, failed int
	var desired *string
	if err := pool.QueryRow(ctx, `SELECT scanned_count, skipped_count, failed_count, desired_state FROM container_registry_namespace_scans WHERE id = $1`, scan).Scan(&scanned, &skipped, &failed, &desired); err != nil {
		t.Fatal(err)
	}
	if scanned != 3 || skipped != 1 || failed != 1 || desired != nil {
		t.Fatalf("counts = %d/%d/%d, desired = %v", scanned, skipped, failed, desired)
	}
	var images int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM images WHERE namespace_id = $1`, namespace).Scan(&images); err != nil || images != 3 {
		t.Fatalf("images = %d, %v, want 3", images, err)
	}
	var registry, name string
	if err := pool.QueryRow(ctx, `SELECT registry, name FROM images WHERE namespace_id = $1 AND tag = '3.12'`, namespace).Scan(&registry, &name); err != nil {
		t.Fatal(err)
	}
	if registry != f.RegistryName || name != f.RegistryName+"/library/python:3.12" {
		t.Fatalf("registry = %q, name = %q, want the registry name %q", registry, name, f.RegistryName)
	}
	// The fixture inserts the scan row, so the creation row is not there: the Machine writes
	// the move to running and the move to succeeded, and a scan_page row only after a failure.
	var moves []string
	rows, err := pool.Query(ctx, `SELECT from_state || '>' || to_state FROM transition_history WHERE target_id = $1 ORDER BY created_at, id`, scan)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		moves = append(moves, m)
	}
	if want := []string{"pending>running", "running>succeeded"}; !slices.Equal(moves, want) {
		t.Fatalf("history rows = %v, want %v", moves, want)
	}
}

func TestScanningTheSamePageAgainUpdatesTheImagesInPlace(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := scanstoretest.New(t, pool)
	scan, namespace, server := f.Scan, f.Namespace, f.Server
	fake := registryclient.NewFake()
	page := registryclient.Page{Images: []registryclient.Image{{Repository: "python", Tag: "3.12", Architecture: "x86_64", ConfigDigest: "sha256:aaa", SizeBytes: 1}}}
	fake.QueuePages(server, "", page)
	m := newStoreScanMachine(t, pool, fake)
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending')`, namespace); err != nil {
		t.Fatal(err)
	}
	page.Images[0].SizeBytes = 2
	fake.QueuePages(server, "", page)
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	var n int
	var size int64
	if err := pool.QueryRow(ctx, `SELECT count(*), max(size_bytes) FROM images WHERE namespace_id = $1`, namespace).Scan(&n, &size); err != nil {
		t.Fatal(err)
	}
	if n != 1 || size != 2 {
		t.Fatalf("images = %d, size = %d, want 1 image of size 2 (scan %s)", n, size, scan)
	}
}

func TestScanningAgainFillsTheEntrypointAndCmd(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := scanstoretest.New(t, pool)
	fake := registryclient.NewFake()
	img := registryclient.Image{Repository: "python", Tag: "3.12", Architecture: "x86_64", ConfigDigest: "sha256:aaa", SizeBytes: 1}
	fake.QueuePages(f.Server, "", registryclient.Page{Images: []registryclient.Image{img}})
	m := newStoreScanMachine(t, pool, fake)
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	read := func() (entrypoint, cmd []string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT entrypoint, cmd FROM images WHERE namespace_id = $1`, f.Namespace).Scan(&entrypoint, &cmd); err != nil {
			t.Fatal(err)
		}
		return entrypoint, cmd
	}
	if entrypoint, cmd := read(); entrypoint != nil || cmd != nil {
		t.Fatalf("entrypoint = %#v, cmd = %#v, want NULL", entrypoint, cmd)
	}

	// The same digest is scanned again.
	img.Entrypoint, img.Cmd = []string{}, []string{"/bin/sh", "-c", "serve"}
	if _, err := pool.Exec(ctx, `INSERT INTO container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending')`, f.Namespace); err != nil {
		t.Fatal(err)
	}
	fake.QueuePages(f.Server, "", registryclient.Page{Images: []registryclient.Image{img}})
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	if entrypoint, cmd := read(); entrypoint == nil || len(entrypoint) != 0 || !slices.Equal(cmd, img.Cmd) {
		t.Fatalf("entrypoint = %#v, cmd = %#v, want empty and %v", entrypoint, cmd, img.Cmd)
	}
}

func TestAStopFailsTheScanAndATransientErrorDoesNot(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	scan := scanstoretest.New(t, pool).Scan
	m := newStoreScanMachine(t, pool, registryclient.Unconfigured{})
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	if s, _ := storeScanState(t, pool, scan); s != "failed" {
		t.Fatalf("state = %s, want failed after a stop", s)
	}
	var desired *string
	if err := pool.QueryRow(ctx, `SELECT desired_state FROM container_registry_namespace_scans WHERE id = $1`, scan).Scan(&desired); err != nil || desired != nil {
		t.Fatalf("desired = %v, %v", desired, err)
	}

	rf := scanstoretest.New(t, pool)
	retry, server := rf.Scan, rf.Server
	fake := registryclient.NewFake()
	fake.FailScan(server, "", context.DeadlineExceeded)
	m = newStoreScanMachine(t, pool, fake)
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	if s, _ := storeScanState(t, pool, retry); s != "running" {
		t.Fatalf("state = %s, want running after a transient error", s)
	}
}

func TestAScanPastItsDeadlineFails(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := scanstoretest.New(t, pool)
	scan, server := f.Scan, f.Server
	fake := registryclient.NewFake()
	fake.FailScan(server, "", context.DeadlineExceeded)
	store, err := workerscan.New(pool, scanstoretest.Secrets(t))
	if err != nil {
		t.Fatal(err)
	}
	m, err := scanmachine.New(store, fake, scanmachine.Options{Deadline: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	driveStoreScan(t, ctx, m)
	// The deadline counts from the move to running, so an older created_at alone does not fail the scan.
	scanstoretest.Exec(t, pool, `UPDATE container_registry_namespace_scans SET created_at = now() - interval '2 hours' WHERE id = @scan`, pgx.NamedArgs{"scan": scan})
	driveStoreScan(t, ctx, m)
	if s, _ := storeScanState(t, pool, scan); s != "running" {
		t.Fatalf("state = %s, want running while the move to running is recent", s)
	}
	scanstoretest.Exec(t, pool, `UPDATE transition_history SET created_at = now() - interval '1 hour'
		WHERE target_id = @scan AND from_state = 'pending' AND to_state = 'running'`, pgx.NamedArgs{"scan": scan})
	driveStoreScan(t, ctx, m)
	if s, _ := storeScanState(t, pool, scan); s != "failed" {
		t.Fatalf("state = %s, want failed past the deadline", s)
	}
}

func TestAScanOfANamespaceBeingPurgedReadsNoMorePages(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := scanstoretest.New(t, pool)
	fake := registryclient.NewFake()
	fake.QueuePages(f.Server, "", registryclient.Page{Images: []registryclient.Image{{Repository: "node", Tag: "22", Architecture: "x86_64", ConfigDigest: "sha256:ccc", SizeBytes: 5}}, Next: "p2"})
	m := newStoreScanMachine(t, pool, fake)
	driveStoreScan(t, ctx, m)
	if _, err := pool.Exec(ctx, `UPDATE container_registry_namespaces SET desired_state = 'purged' WHERE id = $1`, f.Namespace); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		driveStoreScan(t, ctx, m)
	}
	if n := len(fake.Requests); n != 1 {
		t.Fatalf("pages read = %d, want 1", n)
	}
}
