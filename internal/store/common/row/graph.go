package row

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

// Membership is an entity and scopes that own and govern it beside those it was created in.
type Membership struct {
	Entity entity.RuntimeID
	Scopes []entity.RuntimeID
	// Created says the transaction creates the entity: the change mark of the caller stays as it
	// is, as with LinkCreated.
	Created bool
}

// AddMembershipIn makes each scope own and govern the entity. It is idempotent.
func AddMembershipIn(ctx context.Context, g Graph, tx pgx.Tx, m Membership) error {
	if m.Created {
		ctx, _ = graph.WithChangeMark(ctx)
	}
	return g.w.AddMembership(ctx, tx, m.Scopes, []entity.RuntimeID{m.Entity})
}

// RemoveMembershipIn makes each scope stop owning and governing the entity.
func RemoveMembershipIn(ctx context.Context, g Graph, tx pgx.Tx, m Membership) error {
	return g.w.RemoveMembership(ctx, tx, m.Scopes, []entity.RuntimeID{m.Entity})
}

// PurgeIn is Purge with the writer of g.
func PurgeIn(ctx context.Context, g Graph, tx pgx.Tx, spec Purger) (bool, error) {
	return Purge(ctx, g.w, tx, spec)
}
