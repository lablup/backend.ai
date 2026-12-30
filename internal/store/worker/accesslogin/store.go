package workeraccesslogin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/accesslogin/internal/sqlgen"
)

// Store deletes access logins. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker access login store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// DeleteExpiredCodes deletes at most limit logins whose code expired by expiredBy, the earliest
// first, and returns how many it deleted.
func (s *Store) DeleteExpiredCodes(ctx context.Context, expiredBy time.Time, limit int) (int, error) {
	n, err := s.q.DeleteExpiredCodes(ctx, s.pool, sqlgen.DeleteExpiredCodesParams{ExpiredBy: timestamp(expiredBy), Lim: int32(limit)})
	if err != nil {
		return 0, fmt.Errorf("delete the logins of the expired codes: %w", err)
	}
	return int(n), nil
}

// SweepEndedSessionLogins runs one batch of in.
func (s *Store) SweepEndedSessionLogins(ctx context.Context, in ingressfrontend.LoginSweep) (ingressfrontend.SweptLogins, error) {
	row, err := s.q.SweepEndedSessionLogins(ctx, s.pool, sqlgen.SweepEndedSessionLoginsParams{
		AfterID: in.After.UUID(), Lim: int32(in.Limit), ExpiredBy: timestamp(in.ExpiredBy), IdleBefore: timestamp(in.IdleBefore),
	})
	if err != nil {
		return ingressfrontend.SweptLogins{}, fmt.Errorf("delete the logins of the ended login sessions: %w", err)
	}
	return ingressfrontend.SweptLogins{
		Read: int(row.ReadCount), Deleted: int(row.DeletedCount),
		Last: entity.NewFieldID[ingressfrontendid.AccessLoginKind](row.LastID),
	}, nil
}

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
