package workerrevisioncontent

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/common/vfoldermount"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/revisioncontent/internal/sqlgen"
)

// Store reads and completes the incomplete revisions. Build it with New.
type Store struct {
	pool     *pgxpool.Pool
	q        *sqlgen.Queries
	profiles *sessionprofile.Reader
	mounts   *vfoldermount.Reader
	history  *history.Writer
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker revision content store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New(), profiles: sessionprofile.New(), mounts: vfoldermount.New(), history: history.New()}, nil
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

// Complete writes the content of the revision, unless it is complete or gone. It returns the
// reason the values of the revision cannot be stored, empty when they were or nothing was to do.
// A value the database or a decoder rejects is such a reason too; it is recorded in a
// transaction of its own, after the one it broke.
func (s *Store) Complete(ctx context.Context, id deployment.RevisionID) (string, error) {
	var reason string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		reason, err = s.complete(ctx, tx, id.UUID())
		return err
	})
	if db.ValueRejected(err) {
		r := refusal{revision: id.UUID(), reason: err.Error()}
		reason = r.reason
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			rev, found, err := s.lock(ctx, tx, r.revision)
			if err != nil || !found {
				return err
			}
			return s.refuse(ctx, tx, rev, r)
		})
	}
	if err != nil {
		return "", fmt.Errorf("complete the revision %s: %w", id.UUID(), err)
	}
	return reason, nil
}
