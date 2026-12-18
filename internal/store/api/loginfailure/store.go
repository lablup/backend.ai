package loginfailurestore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

// inet is the address as an inet column holds it: an IPv4-mapped IPv6 address is the IPv4 one.
func inet(a netip.Addr) netip.Addr { return a.Unmap() }

// nullUser is the user of a credential key, null while the name is not known to belong to one.
func nullUser(u entity.UserID) uuid.NullUUID {
	if u == (entity.UserID{}) {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: u.UUID(), Valid: true}
}

// Check returns loginfailure.ErrBlocked while key is blocked. It reads the primary.
func (s *Store) Check(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	var blocked bool
	var err error
	switch key.Kind {
	case loginfailure.KindCredential:
		blocked, err = s.q.CredentialBlocked(ctx, s.pools.Primary(), sqlgen.CredentialBlockedParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, ClientIp: inet(key.ClientIP),
			AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	case loginfailure.KindSecondFactor:
		blocked, err = s.q.SecondFactorBlocked(ctx, s.pools.Primary(), sqlgen.SecondFactorBlockedParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	}
	if err != nil {
		return fmt.Errorf("login failure store: check: %w", err)
	}
	if blocked {
		return loginfailure.ErrBlocked
	}
	return nil
}

// RecordFailure counts one failed login of key and removes the counts that have expired.
func (s *Store) RecordFailure(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	pool := s.pools.Primary()
	if err := s.q.DeleteExpiredLoginFailures(ctx, pool); err != nil {
		return fmt.Errorf("login failure store: delete the expired counts: %w", err)
	}
	var err error
	switch key.Kind {
	case loginfailure.KindCredential:
		err = s.q.RecordCredentialFailure(ctx, pool, sqlgen.RecordCredentialFailureParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, UserID: nullUser(key.UserID), ClientIp: inet(key.ClientIP),
			BlockSeconds: s.policy.BlockDuration.Seconds(), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	case loginfailure.KindSecondFactor:
		err = s.q.RecordSecondFactorFailure(ctx, pool, sqlgen.RecordSecondFactorFailureParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP),
			BlockSeconds: s.policy.BlockDuration.Seconds(), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	}
	if err != nil {
		return fmt.Errorf("login failure store: record a failure: %w", err)
	}
	return nil
}

// Clear forgets the count of key.
func (s *Store) Clear(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	var err error
	switch key.Kind {
	case loginfailure.KindCredential:
		err = s.q.ClearCredentialFailures(ctx, s.pools.Primary(), sqlgen.ClearCredentialFailuresParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, ClientIp: inet(key.ClientIP),
		})
	case loginfailure.KindSecondFactor:
		err = s.q.ClearSecondFactorFailures(ctx, s.pools.Primary(), sqlgen.ClearSecondFactorFailuresParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP),
		})
	}
	if err != nil {
		return fmt.Errorf("login failure store: clear: %w", err)
	}
	return nil
}
