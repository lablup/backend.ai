package graph_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func TestTeardownAllRemovesEveryNode(t *testing.T) {
	pool := newPool(t)
	a, b, c := domainID(), domainID(), domainID()
	provisionAll(t, pool, a, b, c)

	mustTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().TeardownAll(t.Context(), tx, []entity.RuntimeID{a, b, a})
	})

	if got := countOf(t, pool, "virtual_entities"); got != 1 {
		t.Errorf("virtual_entities = %d, want 1 (the node of c)", got)
	}
	_ = nodeOf(t, pool, c)
}
