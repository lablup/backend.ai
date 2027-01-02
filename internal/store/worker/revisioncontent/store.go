package workerrevisioncontent

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/revisioncontent/internal/sqlgen"
)

// Store reads the incomplete revisions. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker revision content store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// Incomplete returns at most limit revisions to complete whose id is after after.
func (s *Store) Incomplete(ctx context.Context, after deployment.RevisionID, limit int) ([]deployment.RevisionID, error) {
	ids, err := s.q.ListIncompleteRevisions(ctx, s.pool, sqlgen.ListIncompleteRevisionsParams{After: after.UUID(), Lim: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the incomplete revisions: %w", err)
	}
	out := make([]deployment.RevisionID, len(ids))
	for i, id := range ids {
		out[i] = entity.NewFieldID[deployment.RevisionKind](id)
	}
	return out, nil
}
