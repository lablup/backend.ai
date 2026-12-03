package sql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/store/postgres/plan"
)

const vetDisable = "@sqlc-vet-disable"

// explainSeqScans returns the relations a Seq Scan reads in the generic plan of query.
// Sequential scans are turned off, so a Seq Scan left in the plan means no index serves
// that step, whatever the row count of the table.
func explainSeqScans(ctx context.Context, conn *pgx.Conn, query string) ([]string, error) {
	// One simple-protocol message runs the transaction: pgx would substitute the
	// placeholders of the query itself, and a generic plan needs them left alone.
	results, err := conn.PgConn().Exec(ctx, "BEGIN; SET LOCAL enable_seqscan = off; EXPLAIN (GENERIC_PLAN, FORMAT JSON) "+query+"; ROLLBACK").ReadAll()
	if err != nil {
		return nil, fmt.Errorf("explain: %w", err)
	}
	for _, r := range results {
		if r.Err != nil {
			return nil, fmt.Errorf("explain: %w", r.Err)
		}
		if len(r.Rows) == 1 {
			return plan.SeqScans(r.Rows[0][0])
		}
	}
	return nil, fmt.Errorf("explain returned no plan")
}

// vetQuery is a query of a queries.sql with the text sqlc sends to the database.
type vetQuery struct {
	file     string
	name     string
	text     string
	disabled bool
}

// generatedQueries parses every entry of the sqlc.yaml at the repository root, plus the
// queries.sql files of extra, with `sqlc generate` writing its JSON request instead of Go
// code, and returns their queries.
func generatedQueries(t *testing.T, extra ...string) []vetQuery {
	t.Helper()
	c := loadSqlcConfig(t)
	root, cfg, dir := c.root, c.cfg, c.dir

	var entries []map[string]any
	for _, e := range cfg["sql"].([]any) {
		entries = append(entries, e.(map[string]any))
	}
	files := make([]string, len(entries))
	for i, e := range entries {
		files[i] = filepath.Join(root, e["queries"].(string))
	}
	for i, e := range entries {
		e["schema"] = c.migrations()
		e["queries"] = c.rel(files[i])
		e["gen"] = map[string]any{"json": map[string]any{"out": fmt.Sprintf("out%d", i)}}
		delete(e, "rules")
		delete(e, "database")
	}
	for i, f := range extra {
		abs, err := filepath.Abs(f)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, map[string]any{
			"engine":   "postgresql",
			"schema":   c.migrations(),
			"queries":  c.rel(abs),
			"analyzer": map[string]any{"database": false},
			"gen":      map[string]any{"json": map[string]any{"out": fmt.Sprintf("out%d", len(files)+i)}},
		})
		files = append(files, abs)
	}
	delete(cfg, "rules")
	sqlEntries := make([]any, len(entries))
	for i, e := range entries {
		sqlEntries[i] = e
	}
	cfg["sql"] = sqlEntries
	config := c.write()
	cmd := exec.CommandContext(t.Context(), "go", "tool", "sqlc", "generate", "-f", config)
	cmd.Dir = repoRoot
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlc generate: %v\n%s", err, msg)
	}

	var queries []vetQuery
	for i, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("out%d", i), "codegen_request.json"))
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Queries []struct {
				Name     string   `json:"name"`
				Text     string   `json:"text"`
				Comments []string `json:"comments"`
			} `json:"queries"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		for _, q := range req.Queries {
			disabled := slices.ContainsFunc(q.Comments, func(c string) bool { return strings.Contains(c, vetDisable) })
			queries = append(queries, vetQuery{file: filepath.Base(filepath.Dir(f)) + "/" + filepath.Base(f), name: q.Name, text: q.Text, disabled: disabled})
		}
	}
	return queries
}

// seqScanProblems returns one line per Seq Scan in the plan of a query that is not disabled.
func seqScanProblems(ctx context.Context, conn *pgx.Conn, queries []vetQuery) ([]string, error) {
	var problems []string
	for _, q := range queries {
		if q.disabled {
			continue
		}
		rels, err := explainSeqScans(ctx, conn, q.text)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", q.file, q.name, err)
		}
		for _, rel := range rels {
			problems = append(problems, fmt.Sprintf("%s %s: Seq Scan on %s", q.file, q.name, rel))
		}
	}
	return problems, nil
}

func connect(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), migratedDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// TestVetQueriesNoSeqScan fails when the plan of a query of any queries.sql listed in
// sqlc.yaml has a Seq Scan at any step. A query takes `/* @sqlc-vet-disable */` to be left out.
func TestVetQueriesNoSeqScan(t *testing.T) {
	queries := generatedQueries(t)
	problems, err := seqScanProblems(t.Context(), connect(t), queries)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// TestSeqScanDeepSteps checks the scan check on queries of the shapes the old two-level
// rule missed (testdata/seqscan/cases.sql, tables of the migrations): a Seq Scan in a CTE,
// a subquery and a join of four tables fails; an indexed deep plan and a disabled query pass.
func TestSeqScanDeepSteps(t *testing.T) {
	queries := generatedQueries(t, "testdata/seqscan/cases.sql")
	var own []vetQuery
	for _, q := range queries {
		if strings.HasPrefix(q.file, "seqscan/") {
			own = append(own, q)
		}
	}
	if len(own) == 0 {
		t.Fatal("no query in testdata/seqscan")
	}
	conn := connect(t)
	for _, q := range own {
		t.Run(q.name, func(t *testing.T) {
			problems, err := seqScanProblems(t.Context(), conn, []vetQuery{q})
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(q.name, "Bad") && len(problems) == 0 {
				t.Errorf("the check passed a Seq Scan:\n%s", q.text)
			}
			if strings.HasPrefix(q.name, "Good") && len(problems) > 0 {
				t.Errorf("the check failed a query without a Seq Scan: %v", problems)
			}
		})
	}
}
