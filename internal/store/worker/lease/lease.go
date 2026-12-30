package leasestore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/lease/internal/sqlgen"
)

// Store keeps the leases. Build it with New.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlgen.Queries
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("lease store: pool is required")
	}
	return &Store{pool: pool, q: sqlgen.New()}, nil
}

// TryAcquire takes the lease name for holder for ttl.
func (s *Store) TryAcquire(ctx context.Context, name, holder string, ttl time.Duration) (worker.Lease, bool, error) {
	term, ok, err := db.Optional(s.q.AcquireLease(ctx, s.pool, sqlgen.AcquireLeaseParams{
		Name: name, Holder: holder, TtlSeconds: ttl.Seconds(),
	}))
	if err != nil {
		return worker.Lease{}, false, fmt.Errorf("acquire the lease %s: %w", name, err)
	}
	if !ok {
		return worker.Lease{}, false, nil
	}
	return worker.Lease{Name: name, Holder: holder, Term: term}, true, nil
}

// Renew extends l for ttl from now.
func (s *Store) Renew(ctx context.Context, l worker.Lease, ttl time.Duration) (bool, error) {
	n, err := s.q.RenewLease(ctx, s.pool, sqlgen.RenewLeaseParams{
		TtlSeconds: ttl.Seconds(), Name: l.Name, Holder: l.Holder, Term: l.Term,
	})
	if err != nil {
		return false, fmt.Errorf("renew the lease %s: %w", l.Name, err)
	}
	return n == 1, nil
}

// Release expires l.
func (s *Store) Release(ctx context.Context, l worker.Lease) error {
	err := s.q.ReleaseLease(ctx, s.pool, sqlgen.ReleaseLeaseParams{Name: l.Name, Holder: l.Holder, Term: l.Term})
	if err != nil {
		return fmt.Errorf("release the lease %s: %w", l.Name, err)
	}
	return nil
}

// Held reports whether holder has the lease name and it has not expired. It reads no term: ask
// about a lease of one holder name only while that holder runs one job of it.
func (s *Store) Held(ctx context.Context, name, holder string) (bool, error) {
	held, err := s.q.IsLeaseHeld(ctx, s.pool, sqlgen.IsLeaseHeldParams{Name: name, Holder: holder})
	if err != nil {
		return false, fmt.Errorf("check the lease %s: %w", name, err)
	}
	return held, nil
}

// DeleteRemovedEnvironmentLeases deletes the expired leases whose name is prefix followed by the
// id of an execution environment that no longer exists, and returns how many. A lease that is
// held, or whose environment exists, stays.
func (s *Store) DeleteRemovedEnvironmentLeases(ctx context.Context, prefix string) (int, error) {
	n, err := s.q.DeleteRemovedEnvironmentLeases(ctx, s.pool, prefix)
	if err != nil {
		return 0, fmt.Errorf("delete the leases of removed execution environments: %w", err)
	}
	return int(n), nil
}
