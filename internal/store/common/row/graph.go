package row

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Graph is what a package of store/common that creates and purges an entity itself passes to
// CreateIn and PurgeIn: such a package writes the permission graph through row alone.
type Graph struct{ w *graph.Writer }

// NewGraph returns a Graph.
func NewGraph() Graph { return Graph{w: graph.New()} }

// CreateIn is Create with the writer of g.
func CreateIn[T any](ctx context.Context, g Graph, tx pgx.Tx, spec EntityCreator[T]) (T, error) {
	return Create(ctx, g.w, tx, spec)
}

// PurgeIn is Purge with the writer of g.
func PurgeIn(ctx context.Context, g Graph, tx pgx.Tx, spec Purger) (bool, error) {
	return Purge(ctx, g.w, tx, spec)
}
