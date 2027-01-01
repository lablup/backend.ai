package dbtest

import (
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/seed/minimum"
)

const (
	// usageTimeout bounds the check of the tables a test accessed.
	usageTimeout = 30 * time.Second
	// exitTimeout bounds the wait for the sessions of a test to end, which stores their
	// statistics. A session a test leaves open is not waited for any longer.
	exitTimeout = 2 * time.Second
	// exitPoll is the gap between two looks at the sessions.
	exitPoll = time.Millisecond

	wholeSchema = "schema"
)

// registeredTables returns the tables of the lines of Uses. It is false when the binary
// registers the whole schema.
func registeredTables() (map[string]bool, bool) {
	tables := map[string]bool{}
	for line := range strings.Lines(os.Getenv(usesEnv)) {
		name, _, _ := strings.Cut(line, " ")
		if name == wholeSchema {
			return nil, false
		}
		tables[name] = true
	}
	return tables, true
}

// statements keeps the SQL the connections of a pool ran. It is the tracer of the pool.
type statements struct {
	mu  sync.Mutex
	sql map[string]bool
}

func newStatements() *statements { return &statements{sql: map[string]bool{}} }

func (s *statements) add(sql string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sql[sql] = true
}

// TraceQueryStart implements pgx.QueryTracer.
func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	s.add(data.SQL)
	return ctx
}

// TraceQueryEnd implements pgx.QueryTracer.
func (s *statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TraceBatchStart implements pgx.BatchTracer.
func (s *statements) TraceBatchStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	for _, q := range data.Batch.QueuedQueries {
		s.add(q.SQL)
	}
	return ctx
}

// TraceBatchQuery implements pgx.BatchTracer.
func (s *statements) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}

// TraceBatchEnd implements pgx.BatchTracer.
func (s *statements) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

// words returns the words of the SQL, in lower case.
func (s *statements) words() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	word := regexp.MustCompile(`[a-z0-9_]+`)
	out := map[string]bool{}
	for sql := range s.sql {
		for _, w := range word.FindAllString(strings.ToLower(sql), -1) {
			out[w] = true
		}
	}
	return out
}

// usage compares the tables a test accessed with the registered ones.
type usage struct {
	pool       *pgxpool.Pool
	url        string
	sql        *statements
	registered map[string]bool
	// roots maps a table that exists before the test, a partition included, to the table it
	// is a part of, itself when it is none. A table the test makes is not in it.
	roots map[string]string
}

// watch records the tables of the database of pool, whose tracer is sql, before a test uses it.
func watch(t *testing.T, pool *pgxpool.Pool, sql *statements) *usage {
	t.Helper()
	u := &usage{pool: pool, url: URL(t, pool), sql: sql, roots: map[string]string{}}
	u.registered, _ = registeredTables()
	rows, err := pool.Query(t.Context(), `SELECT c.relname, r.relname FROM pg_class c
		JOIN pg_class r ON r.oid = COALESCE(pg_partition_root(c.oid), c.oid)
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')`)
	if err != nil {
		t.Fatalf("list the tables: %v", err)
	}
	tables, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var t [2]string
		err := row.Scan(&t[0], &t[1])
		return t, err
	})
	if err != nil {
		t.Fatalf("list the tables: %v", err)
	}
	for _, table := range tables {
		u.roots[table[0]] = table[1]
	}
	return u
}

// check fails a test that accessed a table its package does not register. A test that failed
// or was skipped is not checked, so the failure it has stands alone.
func (u *usage) check(t *testing.T) {
	t.Helper()
	if t.Failed() || t.Skipped() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), usageTimeout)
	defer cancel()
	tables, err := u.unregistered(ctx)
	if err != nil {
		t.Errorf("check the tables the test accessed: %v", err)
		return
	}
	if len(tables) > 0 {
		t.Errorf("the test accessed tables the package does not register: %s; run `go generate ./tools/dbuses` and commit uses_gen_test.go",
			strings.Join(tables, ", "))
	}
}

// unregistered returns, in order, the tables the test accessed that its stored result does not
// depend on: those the statistics of the database count and those the SQL of the pool names.
// Left out are the registered tables, the ones the test made and the ones of the rows of
// dbtest/seed/minimum, which the `template` line of Uses stands for. Of the tables the
// statistics count, also the ones a foreign key links to a registered table are left out
// (linkedTables): PostgreSQL accesses them itself. A table the SQL names is not. A connection
// a test opens itself is seen by the statistics only.
// It closes the pool: a session stores its statistics when it ends.
func (u *usage) unregistered(ctx context.Context) ([]string, error) {
	u.endSessions()
	conn, err := pgx.Connect(ctx, u.url)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if err := waitForExit(ctx, conn); err != nil {
		return nil, err
	}
	accessed, err := accessedTables(ctx, conn)
	if err != nil {
		return nil, err
	}
	out := u.missing(slices.Collect(maps.Keys(u.sql.words())))
	if counted := u.missing(accessed); len(counted) > 0 {
		keys, err := foreignKeys(ctx, conn)
		if err != nil {
			return nil, err
		}
		linked := linkedTables(u.registered, keys)
		out = append(out, slices.DeleteFunc(counted, func(name string) bool { return linked[name] })...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// missing returns the tables among names, a partition taken as its table, that the test did not
// make and that are neither registered nor of the rows of dbtest/seed/minimum. A name that is
// no table is left out.
func (u *usage) missing(names []string) []string {
	known := minimumTables()
	var out []string
	for _, name := range names {
		if root, ok := u.roots[name]; ok && !u.registered[root] && !known[root] {
			out = append(out, root)
		}
	}
	return out
}

// endSessions closes the pool of the test.
func (u *usage) endSessions() {
	defer u.pool.Close()
}

// waitForExit waits until conn is the only session of its database, or for exitTimeout.
func waitForExit(ctx context.Context, conn *pgx.Conn) error {
	deadline := time.Now().Add(exitTimeout)
	for {
		var others bool
		err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid() AND backend_type = 'client backend')`).Scan(&others)
		if err != nil {
			return fmt.Errorf("list the sessions: %w", err)
		}
		if !others || time.Now().After(deadline) {
			return nil
		}
		time.Sleep(exitPoll)
	}
}

// accessedTables returns the tables the statistics count a scan or a changed row of.
func accessedTables(ctx context.Context, conn *pgx.Conn) ([]string, error) {
	rows, err := conn.Query(ctx, `SELECT relname FROM pg_stat_user_tables WHERE schemaname = 'public'
		AND COALESCE(seq_scan, 0) + COALESCE(idx_scan, 0) + n_tup_ins + n_tup_upd + n_tup_del > 0`)
	if err != nil {
		return nil, fmt.Errorf("read the statistics: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read the statistics: %w", err)
	}
	return out, nil
}

// minimumTables returns the tables dbtest/seed/minimum inserts into.
func minimumTables() map[string]bool {
	out := map[string]bool{}
	for _, m := range regexp.MustCompile(`INSERT INTO (\w+)`).FindAllStringSubmatch(minimum.SQL(), -1) {
		out[m[1]] = true
	}
	return out
}

// foreignKey is a foreign key from child to parent. cascade is set when a delete of a row of
// the parent deletes the rows of the child.
type foreignKey struct {
	child, parent string
	cascade       bool
}

// foreignKeys returns the foreign keys, with a partition taken as its table.
func foreignKeys(ctx context.Context, conn *pgx.Conn) ([]foreignKey, error) {
	rows, err := conn.Query(ctx, `SELECT child.relname, parent.relname, k.confdeltype = 'c' FROM pg_constraint k
		JOIN pg_class child ON child.oid = COALESCE(pg_partition_root(k.conrelid), k.conrelid)
		JOIN pg_class parent ON parent.oid = COALESCE(pg_partition_root(k.confrelid), k.confrelid)
		WHERE k.contype = 'f'`)
	if err != nil {
		return nil, fmt.Errorf("list the foreign keys: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (foreignKey, error) {
		var k foreignKey
		err := row.Scan(&k.child, &k.parent, &k.cascade)
		return k, err
	})
	if err != nil {
		return nil, fmt.Errorf("list the foreign keys: %w", err)
	}
	return out, nil
}

// linkedTables returns the tables PostgreSQL may access for the foreign keys of the registered
// tables: their parents and children, and the children of every table a cascading delete from
// one of them reaches.
func linkedTables(registered map[string]bool, keys []foreignKey) map[string]bool {
	out := map[string]bool{}
	var deleted []string
	for _, k := range keys {
		if registered[k.child] {
			out[k.parent] = true
		}
		if registered[k.parent] {
			deleted = append(deleted, k.parent)
		}
	}
	seen := map[string]bool{}
	for len(deleted) > 0 {
		table := deleted[len(deleted)-1]
		deleted = deleted[:len(deleted)-1]
		if seen[table] {
			continue
		}
		seen[table] = true
		for _, k := range keys {
			if k.parent != table {
				continue
			}
			out[k.child] = true
			if k.cascade {
				deleted = append(deleted, k.child)
			}
		}
	}
	return out
}
