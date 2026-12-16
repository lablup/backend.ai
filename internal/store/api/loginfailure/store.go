package loginfailurestore

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/store/api/loginfailure/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
	// Policy is the block rule. The zero value is loginfailure.Default.
	Policy loginfailure.Policy
}

// Store runs the operations of the failed logins. Build it with New.
type Store struct {
	pools  *db.Pools
	q      *sqlgen.Queries
	policy loginfailure.Policy
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	if d.Pools == nil {
		return nil, errors.New("login failure store: Pools is required")
	}
	policy := d.Policy
	if policy == (loginfailure.Policy{}) {
		policy = loginfailure.Default()
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	return &Store{pools: d.Pools, q: sqlgen.New(), policy: policy}, nil
}

// Check returns loginfailure.ErrBlocked while name is blocked. It reads the primary.
func (s *Store) Check(ctx context.Context, name string) error {
	blocked, err := s.q.LoginBlocked(ctx, s.pools.Primary(), sqlgen.LoginBlockedParams{
		LoginName: name, AllowedFailCount: int32(s.policy.AllowedFailCount),
	})
	if err != nil {
		return fmt.Errorf("login failure store: check: %w", err)
	}
	if blocked {
		return loginfailure.ErrBlocked
	}
	return nil
}

// RecordFailure counts one failed login of name and removes the counts that have expired.
func (s *Store) RecordFailure(ctx context.Context, name string) error {
	pool := s.pools.Primary()
	if err := s.q.DeleteExpiredLoginFailures(ctx, pool); err != nil {
		return fmt.Errorf("login failure store: delete the expired counts: %w", err)
	}
	err := s.q.RecordLoginFailure(ctx, pool, sqlgen.RecordLoginFailureParams{
		LoginName: name, BlockSeconds: s.policy.BlockDuration.Seconds(), AllowedFailCount: int32(s.policy.AllowedFailCount),
	})
	if err != nil {
		return fmt.Errorf("login failure store: record a failure: %w", err)
	}
	return nil
}

// Clear forgets the count of name.
func (s *Store) Clear(ctx context.Context, name string) error {
	if err := s.q.ClearLoginFailures(ctx, s.pools.Primary(), name); err != nil {
		return fmt.Errorf("login failure store: clear: %w", err)
	}
	return nil
}
