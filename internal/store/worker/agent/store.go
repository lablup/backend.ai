package workeragent

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// Store marks the agents that stopped reporting. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	runtime *runtimeobject.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker agent store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), graph: graph.New(), runtime: runtimeobject.New()}, nil
}

// MarkLost sets at most limit agents whose last report is before the time to LOST, in one
// transaction, and returns how many it set. An agent another server is changing is left for the
// next call.
func (s *Store) MarkLost(ctx context.Context, before time.Time, limit int32) (int, error) {
	var n int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids, err := s.q.MarkLostAgents(ctx, tx, sqlgen.MarkLostAgentsParams{
			LiveStates: []string{string(agent.StatusAlive), string(agent.StatusRestarting)},
			Before:     pgtype.Timestamptz{Time: before, Valid: true},
			BatchSize:  limit,
		})
		n = len(ids)
		return err
	})
	return n, err
}
