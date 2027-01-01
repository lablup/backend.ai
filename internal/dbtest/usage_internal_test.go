package dbtest

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

// linkedSchema is a registered table `reg` with its neighbors by foreign key and tables no
// foreign key links to it. global_entities has the name of a table of the rows of minimum.
const linkedSchema = `
CREATE TABLE above (id int PRIMARY KEY);
CREATE TABLE parent (id int PRIMARY KEY, above_id int REFERENCES above);
CREATE TABLE reg (id int PRIMARY KEY, parent_id int REFERENCES parent);
CREATE TABLE cascaded (id int PRIMARY KEY, reg_id int REFERENCES reg ON DELETE CASCADE);
CREATE TABLE deeper (id int PRIMARY KEY, cascaded_id int REFERENCES cascaded ON DELETE CASCADE);
CREATE TABLE restricted (id int PRIMARY KEY, reg_id int REFERENCES reg);
CREATE TABLE below (id int PRIMARY KEY, restricted_id int REFERENCES restricted);
CREATE TABLE other (id int PRIMARY KEY);
CREATE TABLE apart (id int PRIMARY KEY) PARTITION BY RANGE (id);
CREATE TABLE apart_1 PARTITION OF apart FOR VALUES FROM (0) TO (100);
CREATE TABLE global_entities (id int PRIMARY KEY);
INSERT INTO above VALUES (1);
INSERT INTO parent VALUES (1, 1);
INSERT INTO reg VALUES (1, 1);
INSERT INTO cascaded VALUES (1, 1);
INSERT INTO deeper VALUES (1, 1);`

// linked returns a pool on a database of linkedSchema that is watched with the tables
// registered. The rows are made on a connection of their own and their statistics dropped.
func linked(t *testing.T, registered ...string) (*pgxpool.Pool, *usage) {
	t.Helper()
	t.Setenv(usesEnv, strings.Join(registered, " x\n")+" x\ntemplate x")
	sql := newStatements()
	pool := testdb.New(t, testdb.Template{}, func(c *pgxpool.Config) { c.ConnConfig.Tracer = sql })
	// The statistics of the rows are stored once the session is idle, and then dropped.
	onOwnConnection(t, byURL(t, pool), linkedSchema, "SELECT pg_stat_force_next_flush()", "SELECT pg_stat_reset()")
	u := watch(t, pool, sql)
	// The statements so far are not those of a test.
	clear(sql.sql)
	return pool, u
}

// onOwnConnection runs the statements on a connection of their own, which it closes.
func onOwnConnection(t *testing.T, cfg *pgx.ConnConfig, sqls ...string) {
	t.Helper()
	conn, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, sql := range sqls {
		run(t, conn, sql)
	}
}

// byURL is the configuration of a connection a test opens by URL, which the tracer of the pool
// does not see.
func byURL(t *testing.T, pool *pgxpool.Pool) *pgx.ConnConfig {
	t.Helper()
	cfg, err := pgx.ParseConfig(URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type execer interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

func run(t *testing.T, db execer, sql string) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), db, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Each case removes a table from the registration, or not, and names what the check reports.
func TestUnregisteredTables(t *testing.T) {
	for _, test := range []struct {
		name       string
		registered []string
		pool       string // run on the pool
		direct     string // run on a connection opened by URL
		want       []string
	}{
		{name: "a registered table", registered: []string{"reg"}, pool: "SELECT id FROM reg"},
		{name: "a table that is not registered", registered: []string{"reg"}, pool: "SELECT id FROM other", want: []string{"other"}},
		{
			name: "a join that does not run", registered: []string{"reg"},
			pool: "SELECT reg.id FROM reg JOIN other ON other.id = reg.id WHERE false", want: []string{"other"},
		},
		{name: "a connection of its own", registered: []string{"reg"}, direct: "SELECT id FROM other", want: []string{"other"}},
		{
			name: "a join that does not run with a table a foreign key links", registered: []string{"reg"},
			pool: "SELECT reg.id FROM reg JOIN parent ON parent.id = reg.parent_id WHERE false", want: []string{"parent"},
		},
		{name: "the parent of a foreign key check", registered: []string{"reg"}, pool: "INSERT INTO reg VALUES (2, 1)"},
		{name: "the tables a cascading delete reaches", registered: []string{"reg"}, pool: "DELETE FROM reg"},
		{
			name: "the neighbors by foreign key", registered: []string{"reg"},
			direct: "SELECT 1 FROM parent, cascaded, deeper, restricted",
		},
		{name: "the parent of a parent", registered: []string{"reg"}, direct: "SELECT 1 FROM above", want: []string{"above"}},
		{name: "the child of a child that does not cascade", registered: []string{"reg"}, direct: "SELECT 1 FROM below", want: []string{"below"}},
		{
			name: "a table the test makes", registered: []string{"reg"},
			pool: "CREATE TABLE made (id int); INSERT INTO made VALUES (1); SELECT id FROM made",
		},
		{name: "a table of the rows of minimum", registered: []string{"reg"}, pool: "SELECT id FROM global_entities", want: []string{"global_entities"}},
		{name: "a table of the rows of minimum on a connection of its own", registered: []string{"reg"}, direct: "SELECT id FROM global_entities", want: []string{"global_entities"}},
		{name: "a partition", registered: []string{"reg"}, pool: "INSERT INTO apart VALUES (1)", want: []string{"apart"}},
		{name: "the partition of a registered table", registered: []string{"apart"}, pool: "INSERT INTO apart VALUES (1); SELECT id FROM apart_1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool, u := linked(t, test.registered...)
			if test.pool != "" {
				run(t, pool, test.pool)
			}
			if test.direct != "" {
				onOwnConnection(t, byURL(t, pool), test.direct)
			}
			got, err := u.unregistered(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("unregistered = %v, want %v", got, test.want)
			}
		})
	}
}

func sendBatch(t *testing.T, pool *pgxpool.Pool, batch *pgx.Batch) {
	t.Helper()
	results := pool.SendBatch(t.Context(), batch)
	defer func() {
		if err := results.Close(); err != nil {
			t.Error(err)
		}
	}()
}

// ownTracer is a tracer a test adds, which counts its statements.
type ownTracer struct{ n atomic.Int64 }

func (o *ownTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	o.n.Add(1)
	return ctx
}

func (*ownTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A tracer added with Trace leaves the statements of the pool seen by name, a batch included.
func TestUnregisteredTablesWithATracerOfTheTest(t *testing.T) {
	pool, u := linked(t, "reg")
	own := &ownTracer{}
	cfg := pool.Config()
	Trace(cfg, own)
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	run(t, traced, "SELECT 1 FROM other WHERE false")
	batch := &pgx.Batch{}
	batch.Queue("SELECT 1 FROM above WHERE false")
	sendBatch(t, traced, batch)
	got, err := u.unregistered(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"above", "other"}; !slices.Equal(got, want) || own.n.Load() == 0 {
		t.Errorf("unregistered = %v, want %v; the tracer of the test saw %d statements", got, want, own.n.Load())
	}
}

// The rows a database starts with are in no statistics, so a test that reads nothing passes.
func TestUnregisteredTablesOfAnUnusedDatabase(t *testing.T) {
	t.Setenv(usesEnv, "transition_history x")
	sql := newStatements()
	pool := testdb.New(t, template(t), func(c *pgxpool.Config) { c.ConnConfig.Tracer = sql })
	got, err := watch(t, pool, sql).unregistered(t.Context())
	if err != nil || len(got) != 0 {
		t.Errorf("unregistered = %v, %v; want none", got, err)
	}
}

// A batch and a connection made from the configuration of the pool are seen by name.
func TestUnregisteredTablesOfABatchAndACopiedConfiguration(t *testing.T) {
	pool, u := linked(t, "reg")
	batch := &pgx.Batch{}
	batch.Queue("SELECT 1 FROM other WHERE false")
	sendBatch(t, pool, batch)
	onOwnConnection(t, pool.Config().ConnConfig, "SELECT 1 FROM above WHERE false")
	got, err := u.unregistered(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"above", "other"}; !slices.Equal(got, want) {
		t.Errorf("unregistered = %v, want %v", got, want)
	}
}

// New fails a test that passes with the name of the table, and adds nothing to one that failed.
func TestNewChecksTheTablesOfATest(t *testing.T) {
	const child = "DBTEST_USAGE_CHILD"
	if mode := os.Getenv(child); mode != "" {
		t.Setenv(usesEnv, "transition_history x")
		pool := New(t)
		run(t, pool, "SELECT count(*) FROM login_history")
		if mode == "failed" {
			t.Error("a failure of the test")
		}
		return
	}
	testdb.AdminURL(t)
	t.Parallel()
	const report = "the package does not register: login_history;"
	for mode, reported := range map[string]bool{"passing": true, "failed": false} {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNewChecksTheTablesOfATest$")
		cmd.Env = append(os.Environ(), child+"="+mode)
		out, err := cmd.CombinedOutput()
		if err == nil || strings.Contains(string(out), report) != reported {
			t.Errorf("%s: error %v, output %s", mode, err, out)
		}
	}
}

// The time the check adds to a test: the list of the tables before the test, and after it the
// statistics with one table to look the foreign keys up for. `go test -v` shows it; the jobs of
// CI that run this package do not.
func TestUsageCheckTime(t *testing.T) {
	const rounds = 10
	t.Setenv(usesEnv, "transition_history x")
	var before, after time.Duration
	for range rounds {
		sql := newStatements()
		pool := testdb.New(t, template(t), func(c *pgxpool.Config) { c.ConnConfig.Tracer = sql })
		start := time.Now()
		u := watch(t, pool, sql)
		before += time.Since(start)
		run(t, pool, "SELECT count(*) FROM login_history")
		start = time.Now()
		if _, err := u.unregistered(t.Context()); err != nil {
			t.Fatal(err)
		}
		after += time.Since(start)
	}
	t.Logf("dbtest usage check: %v before and %v after a test, the mean of %d", before/rounds, after/rounds, rounds)
}
