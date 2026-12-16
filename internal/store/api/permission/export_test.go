package permissionstore

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[permission.OrderField]) { return s.spec, s.orders }

// HeldOf runs the read of Held as the actor, in a transaction that is rolled back.
func HeldOf(ctx context.Context, s *Store, pool *pgxpool.Pool, h HeldAs) ([]permission.Held, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(h.Actor, h.Actor))
	return heldRead{s: s, actor: h.Actor, queries: h.Queries}.Read(ctx, tx, pipeline.Granted{})
}

// HeldAs is the actor and the questions of HeldOf.
type HeldAs struct {
	Actor   requestctx.ActorUser
	Queries []permission.HeldQuery
}
