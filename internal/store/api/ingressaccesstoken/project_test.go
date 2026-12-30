package ingressaccesstokenstore

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/plan"
)

// TestProjectSearchPlan checks that an index serves every table of the statement of the project
// search: with sequential scans turned off its plan has none.
func TestProjectSearchPlan(t *testing.T) {
	s := newUnconnected(t)
	pool := dbtest.ReadOnly(t)
	where := search.And(
		inProject(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))),
		readableIngress(entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))),
	)
	none := false
	for _, filter := range []ingressfrontend.TokenFilter{{}, {HasUser: &none}} {
		for _, dir := range []query.Direction{query.Asc, query.Desc} {
			order, err := search.Resolve(s.spec, s.orders, []query.Order[ingressfrontend.TokenOrderField]{{Field: ingressfrontend.TokenOrderExpiresAt, Direction: dir}})
			if err != nil {
				t.Fatal(err)
			}
			stmt, err := s.spec.Statement(search.Query{Where: search.And(s.filters.Cond(filter), where), Order: order, Columns: columns()})
			if err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&raw); err != nil {
				t.Fatalf("explain: %v\n%s", err, stmt.SQL)
			}
			scanned, err := plan.SeqScans(raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(scanned) != 0 {
				t.Errorf("direction %d has a Seq Scan on %v:\n%s", dir, scanned, stmt.SQL)
			}
			t.Log(string(raw))
		}
	}
}
