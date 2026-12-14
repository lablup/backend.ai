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

// RecordFailure writes the failure row of r in its own transaction.
func (s *Store) RecordFailure(ctx context.Context, r worker.FailureRecord) error {
	f := history.Failure{
		Target:    r.Target,
		From:      lifecycle.State(r.Failure.State),
		To:        lifecycle.State(r.Failure.To),
		Phase:     r.Failure.Phase,
		ErrorCode: r.Failure.Code,
		Message:   r.Failure.Message,
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := s.w.RecordFailure(ctx, tx, f)
		return err
	})
}
