package workerscan_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespacescan"
)

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// fixture is a scan, its namespace and the target of its server.
type fixture struct {
	scan, namespace uuid.UUID
	registryName    string
	server          registryclient.Target
}

// provisionNode makes the permission graph node of the namespace, as its creation does.
func provisionNode(t *testing.T, pool *pgxpool.Pool, id entity.ContainerRegistryNamespaceID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, id.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// newScan inserts a ready server whose registry_name differs from the host of its URL and namespace and a pending scan of the whole namespace.
func newScan(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	host := "cr" + tail() + ".example.com"
	name := "reg-" + tail()
	var registry uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (registry_name, url, type, settings, ssl_verify) VALUES ($1, $2, 'harbor2', '{}', true) RETURNING id`,
		name, "https://"+host).Scan(&registry); err != nil {
		t.Fatal(err)
	}
	var namespace, scan uuid.UUID
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registry_namespaces (registry_id, namespace, settings, is_global) VALUES ($1, 'library', '{}', true) RETURNING id`,
		registry).Scan(&namespace); err != nil {
		t.Fatal(err)
	}
	provisionNode(t, pool, entity.NewID[entity.ContainerRegistryNamespaceKind](namespace))
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending') RETURNING id`,
		namespace).Scan(&scan); err != nil {
		t.Fatal(err)
	}
	return fixture{scan: scan, namespace: namespace, registryName: name, server: registryclient.Target{Type: "harbor2", URL: "https://" + host, Namespace: "library"}}
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func state(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (string, string) {
	t.Helper()
	var s, c string
	if err := pool.QueryRow(t.Context(), `SELECT state, COALESCE(cursor, '<null>') FROM container_registry_namespace_scans WHERE id = $1`, id).Scan(&s, &c); err != nil {
		t.Fatal(err)
	}
	return s, c
}

// drive runs the Steps and the Action of the Machine once each, in the order a scan needs, as
// the reconcile loop does: candidates, current rows, apply.
func drive(t *testing.T, ctx context.Context, m *scanmachine.Machine) {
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

func newMachine(t *testing.T, pool *pgxpool.Pool, c registryclient.Scanner) *scanmachine.Machine {
	t.Helper()
	store, err := workerscan.New(pool, plainSecrets(t))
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
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := newScan(t, pool)
	scan, namespace, server := f.scan, f.namespace, f.server
	fake := registryclient.NewFake()
	img := func(repo, tag string) registryclient.Image {
		return registryclient.Image{Repository: repo, Tag: tag, Architecture: "x86_64", ConfigDigest: "sha256:" + tail(), SizeBytes: 100, Labels: map[string]string{"k": "v"}}
	}
	fake.QueuePages(server, "",
		registryclient.Page{Images: []registryclient.Image{img("python", "3.12"), img("python", "3.13")}, Skipped: 1, Next: "p2"},
		registryclient.Page{Images: []registryclient.Image{img("node", "22")}, Failed: 1},
	)
	m := newMachine(t, pool, fake)
	for range 4 {
		drive(t, ctx, m)
	}
	if s, c := state(t, pool, scan); s != "succeeded" || c != "" {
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
	if registry != f.registryName || name != f.registryName+"/library/python:3.12" {
		t.Fatalf("registry = %q, name = %q, want the registry name %q", registry, name, f.registryName)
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
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := newScan(t, pool)
	scan, namespace, server := f.scan, f.namespace, f.server
	fake := registryclient.NewFake()
	page := registryclient.Page{Images: []registryclient.Image{{Repository: "python", Tag: "3.12", Architecture: "x86_64", ConfigDigest: "sha256:aaa", SizeBytes: 1}}}
	fake.QueuePages(server, "", page)
	m := newMachine(t, pool, fake)
	for range 3 {
		drive(t, ctx, m)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO container_registry_namespace_scans (namespace_id, desired_state, state) VALUES ($1, 'succeeded', 'pending')`, namespace); err != nil {
		t.Fatal(err)
	}
	page.Images[0].SizeBytes = 2
	fake.QueuePages(server, "", page)
	for range 3 {
		drive(t, ctx, m)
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

func TestAStopFailsTheScanAndATransientErrorDoesNot(t *testing.T) {
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	scan := newScan(t, pool).scan
	m := newMachine(t, pool, registryclient.Unconfigured{})
	for range 3 {
		drive(t, ctx, m)
	}
	if s, _ := state(t, pool, scan); s != "failed" {
		t.Fatalf("state = %s, want failed after a stop", s)
	}
	var desired *string
	if err := pool.QueryRow(ctx, `SELECT desired_state FROM container_registry_namespace_scans WHERE id = $1`, scan).Scan(&desired); err != nil || desired != nil {
		t.Fatalf("desired = %v, %v", desired, err)
	}

	rf := newScan(t, pool)
	retry, server := rf.scan, rf.server
	fake := registryclient.NewFake()
	fake.FailScan(server, "", context.DeadlineExceeded)
	m = newMachine(t, pool, fake)
	for range 3 {
		drive(t, ctx, m)
	}
	if s, _ := state(t, pool, retry); s != "running" {
		t.Fatalf("state = %s, want running after a transient error", s)
	}
}

func TestAScanPastItsDeadlineFails(t *testing.T) {
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := newScan(t, pool)
	scan, server := f.scan, f.server
	fake := registryclient.NewFake()
	fake.FailScan(server, "", context.DeadlineExceeded)
	store, err := workerscan.New(pool, plainSecrets(t))
	if err != nil {
		t.Fatal(err)
	}
	m, err := scanmachine.New(store, fake, scanmachine.Options{Deadline: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	drive(t, ctx, m)
	// The deadline counts from the move to running, so an older created_at alone does not fail the scan.
	exec(t, pool, `UPDATE container_registry_namespace_scans SET created_at = now() - interval '2 hours' WHERE id = $1`, scan)
	drive(t, ctx, m)
	if s, _ := state(t, pool, scan); s != "running" {
		t.Fatalf("state = %s, want running while the move to running is recent", s)
	}
	exec(t, pool, `UPDATE transition_history SET created_at = now() - interval '1 hour'
		WHERE target_id = $1 AND from_state = 'pending' AND to_state = 'running'`, scan)
	drive(t, ctx, m)
	if s, _ := state(t, pool, scan); s != "failed" {
		t.Fatalf("state = %s, want failed past the deadline", s)
	}
}

func TestAScanOfANamespaceBeingPurgedReadsNoMorePages(t *testing.T) {
	pool := dbtest.New(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	f := newScan(t, pool)
	fake := registryclient.NewFake()
	fake.QueuePages(f.server, "", registryclient.Page{Images: []registryclient.Image{{Repository: "node", Tag: "22", Architecture: "x86_64", ConfigDigest: "sha256:ccc", SizeBytes: 5}}, Next: "p2"})
	m := newMachine(t, pool, fake)
	drive(t, ctx, m)
	if _, err := pool.Exec(ctx, `UPDATE container_registry_namespaces SET desired_state = 'purged' WHERE id = $1`, f.namespace); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		drive(t, ctx, m)
	}
	if n := len(fake.Requests); n != 1 {
		t.Fatalf("pages read = %d, want 1", n)
	}
}
