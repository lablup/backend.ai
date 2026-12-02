// Package searchtest holds the test helpers of the search frame.
package searchtest

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
)

// CheckOrderIndexes fails the test when the plan of the first page of an order by any
// field of m, ascending or descending, has a Seq Scan. Sequential scans are turned off
// for the check, so a plan that still has one means no index serves the order. The tables
// of the database hold the data of the check: an index is used whatever the row count.
func CheckOrderIndexes[F comparable](t testing.TB, pool *pgxpool.Pool, s *search.Spec, m search.OrderMap[F]) {
	t.Helper()
	type named struct {
		name  string
		field F
	}
	fields := make([]named, 0, len(m))
	for f := range m {
		fields = append(fields, named{name: fmt.Sprint(f), field: f})
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })

	for _, f := range fields {
		for _, dir := range []query.Direction{query.Asc, query.Desc} {
			order, err := search.Resolve(s, m, []query.Order[F]{{Field: f.field, Direction: dir}})
			if err != nil {
				t.Fatalf("order by %s: %v", f.name, err)
			}
			stmt, err := s.Statement(search.Query{
				Order:   order,
				Columns: []schema.Column{s.IDColumn()},
			})
			if err != nil {
				t.Fatalf("order by %s: %v", f.name, err)
			}
			if node := seqScan(t, pool, stmt); node != "" {
				t.Errorf("order by %s direction %d has a Seq Scan on %s:\n%s", f.name, dir, node, stmt.SQL)
			}
		}
	}
}

// seqScan returns the relation of the first Seq Scan in the plan of stmt, or "".
func seqScan(t testing.TB, pool *pgxpool.Pool, stmt search.Statement) string {
	t.Helper()
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&raw); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	var plans []struct{ Plan planNode }
	if err := json.Unmarshal(raw, &plans); err != nil {
		t.Fatalf("parse the plan: %v", err)
	}
	for _, p := range plans {
		if rel, found := p.Plan.seqScan(); found {
			return rel
		}
	}
	return ""
}

type planNode struct {
	NodeType     string     `json:"Node Type"`
	RelationName string     `json:"Relation Name"`
	Plans        []planNode `json:"Plans"`
}

func (n planNode) seqScan() (string, bool) {
	if n.NodeType == "Seq Scan" {
		return n.RelationName, true
	}
	for _, c := range n.Plans {
		if rel, ok := c.seqScan(); ok {
			return rel, true
		}
	}
	return "", false
}
