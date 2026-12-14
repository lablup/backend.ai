package workerhistory

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Store records the failures. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	w    *history.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker history store: pool is required")
	}
	return &Store{pool: pool, w: history.New()}, nil
}

// RecordFailures writes the failure rows of rs in one transaction of its own.
func (s *Store) RecordFailures(ctx context.Context, rs []worker.FailureRecord) error {
	fs := make([]history.Failure, 0, len(rs))
	for _, r := range rs {
		fs = append(fs, history.Failure{
			Target:    r.Target,
			From:      lifecycle.State(r.Failure.State),
			To:        lifecycle.State(r.Failure.To),
			Phase:     r.Failure.Phase,
			ErrorCode: r.Failure.Code,
			Message:   r.Failure.Message,
		})
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.w.Record(ctx, tx, history.Changes{Failures: fs})
	})
}
