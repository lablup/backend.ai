// Package tmpbai3846_test is the temporary measurement of BAI-3846. Not for merge. Every line of
// its output starts with "BAI3846|".
package tmpbai3846_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

const (
	measureEnv = "BAI3846_MEASURE"
	templEnv   = "BAI3846_TEMPLATE"
	urlEnv     = "TEST_DATABASE_URL"

	rounds        = 2
	cellTime      = 2 * time.Second
	splitCount    = 4
	noDropLimit   = 60
	totalDeadline = 15 * time.Minute
)

// cell is one combination of the measurement.
type cell struct {
	lock     bool
	strategy string
	split    int
	conc     int
	drop     bool
}

func (c cell) String() string {
	lock := "off"
	if c.lock {
		lock = "on"
	}
	return fmt.Sprintf("strategy=%s lock=%s templates=%d conc=%d drop=%t", c.strategy, lock, c.split, c.conc, c.drop)
}

type result struct {
	wait, create, drop []float64
	rates, cpu         []float64
	errors             int
	firstError         string
}

type cpuTimes struct{ busy, total float64 }

// readCPU reads the CPU times of the host, which the service container shares.
func readCPU(t *testing.T) cpuTimes {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(string(data), "\n")
	var out cpuTimes
	for i, field := range strings.Fields(line)[1:] {
		v, err := strconv.ParseFloat(field, 64)
		if err != nil {
			t.Fatal(err)
		}
		// guest and guest_nice are part of user and nice.
		if i > 7 {
			break
		}
		out.total += v
		// idle and iowait
		if i != 3 && i != 4 {
			out.busy += v
		}
	}
	return out
}

func connect(ctx context.Context, t *testing.T, database string) *pgx.Conn {
	cfg, err := pgx.ParseConfig(os.Getenv(urlEnv))
	if err != nil {
		t.Fatal(err)
	}
	if database != "" {
		cfg.Database = database
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func exec(ctx context.Context, t *testing.T, sql string) {
	conn := connect(ctx, t, "")
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// runner runs the workers of one round of a cell.
type runner struct {
	cell      cell
	templates []string
	deadline  time.Time
	next      atomic.Int64
	mu        sync.Mutex
	res       *result
	made      []string
}

func (r *runner) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.res.errors++
	if r.res.firstError == "" {
		r.res.firstError = err.Error()
	}
}

// create does what testdb does for one database.
func (r *runner) create(ctx context.Context, t *testing.T, name string) bool {
	n := r.next.Add(1)
	tmpl := r.templates[int(n)%len(r.templates)]
	admin := connect(ctx, t, "")
	defer func() { _ = admin.Close(ctx) }()
	var wait float64
	if r.cell.lock {
		start := time.Now()
		if err := testdb.Lock(ctx, admin, tmpl); err != nil {
			r.fail(err)
			return false
		}
		wait = testdb.Millis(start)
	}
	start := time.Now()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+tmpl+" STRATEGY "+r.cell.strategy); err != nil {
		r.fail(err)
		return false
	}
	took := testdb.Millis(start)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.res.wait = append(r.res.wait, wait)
	r.res.create = append(r.res.create, took)
	return true
}

func (r *runner) drop(ctx context.Context, t *testing.T, name string) {
	start := time.Now()
	exec(ctx, t, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	took := testdb.Millis(start)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.res.drop = append(r.res.drop, took)
}

func (r *runner) work(ctx context.Context, t *testing.T) {
	for time.Now().Before(r.deadline) && (r.cell.drop || r.next.Load() < noDropLimit) {
		name := "m_" + strings.ToLower(rand.Text())
		if !r.create(ctx, t, name) {
			continue
		}
		if r.cell.drop {
			r.drop(ctx, t, name)
			continue
		}
		r.mu.Lock()
		r.made = append(r.made, name)
		r.mu.Unlock()
	}
}

func runRound(ctx context.Context, t *testing.T, r *runner) {
	before := len(r.res.create)
	cpu := readCPU(t)
	start := time.Now()
	r.deadline = start.Add(cellTime)
	var wg sync.WaitGroup
	for range r.cell.conc {
		wg.Go(func() { r.work(ctx, t) })
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	after := readCPU(t)
	r.res.rates = append(r.res.rates, float64(len(r.res.create)-before)/elapsed)
	r.res.cpu = append(r.res.cpu, 100*(after.busy-cpu.busy)/max(after.total-cpu.total, 1))
	// The drops of a cell without drops are not measured.
	for _, name := range r.made {
		exec(ctx, t, "DROP DATABASE "+name+" WITH (FORCE)")
	}
	r.made = nil
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[int(p*float64(len(sorted)-1))]
}

func list(values []float64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strings.Join(parts, "/")
}

func templateSize(ctx context.Context, t *testing.T, name string) {
	conn := connect(ctx, t, name)
	defer func() { _ = conn.Close(ctx) }()
	var version string
	var total, template0, files int64
	err := conn.QueryRow(ctx, `SELECT version(), pg_database_size(current_database()), pg_database_size('template0'),
		(SELECT count(*) FROM pg_class WHERE relkind IN ('r', 'i', 't', 'm', 'S'))`).Scan(&version, &total, &template0, &files)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BAI3846|server %s\n", version)
	fmt.Printf("BAI3846|size total_bytes=%d template0_bytes=%d relations_with_storage=%d\n", total, template0, files)
	rows, err := conn.Query(ctx, `SELECT CASE WHEN n.nspname IN ('pg_catalog', 'information_schema') THEN 'catalog'
			WHEN n.nspname = 'pg_toast' THEN 'toast' ELSE 'user' END,
		CASE c.relkind WHEN 'i' THEN 'index' WHEN 'S' THEN 'sequence' ELSE 'table' END,
		count(*), sum(pg_relation_size(c.oid, 'main'))::bigint,
		sum(pg_relation_size(c.oid, 'fsm') + pg_relation_size(c.oid, 'vm'))::bigint,
		count(*) FILTER (WHERE pg_relation_size(c.oid, 'main') = 0)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'i', 't', 'm', 'S') GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var group, kind string
		var count, main, maps, empty int64
		if err := rows.Scan(&group, &kind, &count, &main, &maps, &empty); err != nil {
			t.Fatal(err)
		}
		fmt.Printf("BAI3846|size group=%s kind=%s count=%d main_bytes=%d fsm_vm_bytes=%d empty=%d\n", group, kind, count, main, maps, empty)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestMeasureCreate(t *testing.T) {
	if os.Getenv(measureEnv) == "" {
		t.Skip(measureEnv + " is not set")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), totalDeadline)
	defer cancel()
	tmpl := os.Getenv(templEnv)
	templateSize(ctx, t, tmpl)

	splits := make([]string, splitCount)
	for i := range splits {
		splits[i] = "split_" + strconv.Itoa(i)
		exec(ctx, t, "CREATE DATABASE "+splits[i]+" TEMPLATE "+tmpl)
		exec(ctx, t, "ALTER DATABASE "+splits[i]+" IS_TEMPLATE true")
	}
	var cells []cell
	for _, conc := range []int{1, 4, 8, 16} {
		for _, strategy := range []string{"wal_log", "file_copy"} {
			cells = append(cells,
				cell{lock: true, strategy: strategy, split: 1, conc: conc, drop: true},
				cell{lock: false, strategy: strategy, split: 1, conc: conc, drop: true},
				cell{lock: true, strategy: strategy, split: splitCount, conc: conc, drop: true})
			if conc == 1 || conc == 8 {
				cells = append(cells, cell{lock: false, strategy: strategy, split: 1, conc: conc})
			}
		}
	}
	results := make([]result, len(cells))
	// The rounds go over all cells in turn, so a drift of the host reaches every cell.
	for range rounds {
		for i, c := range cells {
			templates := []string{tmpl}
			if c.split > 1 {
				templates = splits
			}
			runRound(ctx, t, &runner{cell: c, templates: templates, res: &results[i]})
		}
	}
	for i, c := range cells {
		r := results[i]
		fmt.Printf("BAI3846|create %s n=%d per_sec=%s cpu_pct=%s create_p50=%.1f create_p95=%.1f wait_p50=%.1f wait_p95=%.1f drop_p50=%.1f drop_p95=%.1f errors=%d %q\n",
			c, len(r.create), list(r.rates), list(r.cpu),
			percentile(r.create, 0.5), percentile(r.create, 0.95),
			percentile(r.wait, 0.5), percentile(r.wait, 0.95),
			percentile(r.drop, 0.5), percentile(r.drop, 0.95), r.errors, r.firstError)
	}
}
