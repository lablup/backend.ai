package migrationtest_test

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// filesBefore returns the migrations whose number is below number.
func filesBefore(t *testing.T, number string) fs.FS {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, name := range names {
		if prefix, _, _ := strings.Cut(name, "_"); prefix < number {
			data, err := fs.ReadFile(migrations.Files, name)
			if err != nil {
				t.Fatal(err)
			}
			files[name] = &fstest.MapFile{Data: data}
		}
	}
	return files
}

// captureStderr runs run with os.Stderr in a file and returns its answer and what it wrote.
func captureStderr(t *testing.T, run func() int) (int, string) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	previous := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = previous }()
	code := run()
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(data)
}

// `manager seed apply` stops on a database that came from main until 0153 moves its metric preset
// categories to the ids of the seed files, then succeeds and changes nothing when run again.
// It is not parallel: it replaces os.Stderr, where the command writes its error.
func TestSeedApplyRunsOnADatabaseMovedFromMain(t *testing.T) {
	// 0047 renames the tables of main.
	pool := migrationtest.NewFrom(t, filesBefore(t, "0047"))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	exec(t, pool, `INSERT INTO public.prometheus_query_preset_categories (name) VALUES ('container'), ('vllm-inference')`)
	exec(t, pool, `INSERT INTO public.metric_presets (name, metric_name, query_template, category_id, options)
		SELECT 'Per-Kernel Resource Metric — Instant Value (sum)', 'backendai_container_utilization',
			'sum by (${{group_by}})(backendai_container_utilization{${{labels}}})', id, '{"filter_labels": [], "group_labels": []}'
		FROM public.prometheus_query_preset_categories WHERE name = 'container'`)
	if err := migrate.UpFS(t.Context(), db, filesBefore(t, "0153")); err != nil {
		t.Fatal(err)
	}
	seed := func() int {
		return app.SeedMain([]string{"apply", "../../../seeds/manager", "-postgres-url", dbtest.URL(t, pool)})
	}
	text := func(query string) string {
		var out string
		if err := pool.QueryRow(t.Context(), query).Scan(&out); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return out
	}
	code, errOut := captureStderr(t, seed)
	if code != 1 || !strings.Contains(errOut, "metric-preset-category_create_conflict") {
		t.Fatalf("seed before 0153 = %d: %s, want 1 and the category conflict", code, errOut)
	}
	if got := text(`SELECT count(*)::text FROM public.metric_preset_categories`); got != "2" {
		t.Fatalf("categories after the failed seed = %s, want the 2 of main", got)
	}

	if err := migrate.Up(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if code := seed(); code != 0 {
		t.Fatalf("seed = %d, want 0", code)
	}
	rows := `SELECT (SELECT string_agg(c::text, ';' ORDER BY c.id) FROM public.metric_preset_categories c)
		|| (SELECT string_agg(p::text, ';' ORDER BY p.id) FROM public.metric_presets p)`
	applied := text(rows)
	if code := seed(); code != 0 {
		t.Fatalf("second seed = %d, want 0", code)
	}
	if got := text(rows); got != applied {
		t.Errorf("the second seed changed the rows:\n before %s\n after %s", applied, got)
	}
	// The preset of main keeps its id and is not made a second time.
	if got := text(`SELECT count(*)::text FROM public.metric_presets WHERE name = 'Per-Kernel Resource Metric — Instant Value (sum)'`); got != "1" {
		t.Errorf("presets of the name = %s, want 1", got)
	}
	if got := text(`SELECT count(*)::text FROM public.metric_presets WHERE category_id IS NULL`); got != "0" {
		t.Errorf("presets without a category = %s, want 0", got)
	}
}
