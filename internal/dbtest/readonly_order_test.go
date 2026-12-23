package dbtest_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// recorder keeps the failures of a check instead of failing the test.
type recorder struct {
	testing.TB
	errors []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// The order index check fails for an order without an index on the database that the tests
// share, whose tables are empty.
func TestOrderIndexCheckOnTheReadOnlyDatabase(t *testing.T) {
	t.Parallel()
	pool := dbtest.ReadOnly(t)
	s, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Domains,
		Entity:    domain.Type(),
		ID:        schema.DomainsID,
		CreatedAt: schema.DomainsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{TB: t}
	searchtest.CheckOrderIndexes(rec, pool, s, search.OrderMap[string]{
		"name":        search.Col(schema.DomainsName),
		"description": search.NullableCol(schema.DomainsDescription), // no index
	})
	if len(rec.errors) != 2 {
		t.Fatalf("errors = %d, want 2 (description asc and desc): %v", len(rec.errors), rec.errors)
	}
	for _, e := range rec.errors {
		if !strings.Contains(e, "order by description") || !strings.Contains(e, "Seq Scan on domains") {
			t.Errorf("error = %q", e)
		}
	}
}
