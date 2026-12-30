package workerreleasedfrontend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressrules "github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend/internal/sqlgen"
)

// Store reads and removes the releasing ingress frontends. Build it with New.
type Store struct {
	pool  *pgxpool.Pool
	q     *sqlgen.Queries
	claim *ingressclaim.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker released frontend store: pool is required")
	}
	claim, err := ingressclaim.New(ingressrules.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool, q: sqlgen.New(), claim: claim}, nil
}

// Due returns at most limit frontends that are releasing for grace or longer.
func (s *Store) Due(ctx context.Context, grace time.Duration, limit int) ([]ingressrules.Released, error) {
	rows, err := s.q.ListReleasedFrontends(ctx, s.pool, sqlgen.ListReleasedFrontendsParams{
		Grace: pgtype.Interval{Microseconds: grace.Microseconds(), Valid: true}, Lim: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the releasing frontends: %w", err)
	}
	out := make([]ingressrules.Released, len(rows))
	for i, r := range rows {
		out[i] = ingressrules.Released{
			Frontend: r.ID, EnvironmentID: r.ExecutionEnvironmentID,
		}
	}
	return out, nil
}

// Remove deletes the releasing frontend, whose routes are deleted.
func (s *Store) Remove(ctx context.Context, id ingressfrontend.FrontendID) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.claim.RemoveReleased(ctx, tx, id.UUID())
	})
	if err != nil {
		return fmt.Errorf("remove the ingress frontend %s: %w", id, err)
	}
	return nil
}

// Defer puts the releasing frontend behind the others.
func (s *Store) Defer(ctx context.Context, id ingressfrontend.FrontendID) error {
	if err := s.q.DeferReleasedFrontend(ctx, s.pool, id); err != nil {
		return fmt.Errorf("defer the ingress frontend %s: %w", id, err)
	}
	return nil
}
