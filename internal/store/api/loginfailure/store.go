package loginfailurestore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/loginfailure/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
	// Gate gives ReadPublic the public scope and decides the READ of CheckOwn.
	Gate *rbacstore.Gate
	// Policy is the block rule. The zero value is loginfailure.Default.
	Policy loginfailure.Policy
}

// Store runs the operations of the failed logins. Build it with New.
type Store struct {
	env    pipeline.Env
	q      *sqlgen.Queries
	policy loginfailure.Policy
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("login failure store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("login failure store: Gate is required")
	}
	policy := d.Policy
	if policy == (loginfailure.Policy{}) {
		policy = loginfailure.Default()
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	return &Store{env: pipeline.Env{Pools: d.Pools, Gate: d.Gate}, q: sqlgen.New(), policy: policy}, nil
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
	blocked, err := pipeline.ReadPublic(ctx, s.env, blockedRead{s: s, key: key})
	if err != nil {
		return fmt.Errorf("login failure store: check: %w", err)
	}
	if blocked {
		return loginfailure.ErrBlocked
	}
	return nil
}

// CheckOwn is Check of the second factor key of a signed-in user, as a pipeline.Read with the
// READ of the user (SelfOnly): the key of any other user is Forbidden, except for a superadmin.
func (s *Store) CheckOwn(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	if key.Kind != loginfailure.KindSecondFactor {
		return fmt.Errorf("login failure store: check own: the key kind %q has no user", key.Kind)
	}
	blocked, err := pipeline.Read(ctx, s.env, ownBlockedRead{s: s, key: key})
	if err != nil {
		return fmt.Errorf("login failure store: check own: %w", err)
	}
	if blocked {
		return loginfailure.ErrBlocked
	}
	return nil
}

// RecordFailure counts one failed login of key and removes the counts that have expired. It
// commits in its own transaction, so the refusal of the login does not roll the count back.
func (s *Store) RecordFailure(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	if _, err := pipeline.WriteAsWorker(ctx, s.env, recordWrite{s: s, key: key}); err != nil {
		return fmt.Errorf("login failure store: record a failure: %w", err)
	}
	return nil
}

// Clear forgets the count of key.
func (s *Store) Clear(ctx context.Context, key loginfailure.Key) error {
	if err := key.Validate(); err != nil {
		return err
	}
	if _, err := pipeline.WriteAsWorker(ctx, s.env, clearWrite{s: s, key: key}); err != nil {
		return fmt.Errorf("login failure store: clear: %w", err)
	}
	return nil
}

// blockedRead reads whether a key is blocked, before the requester is known.
type blockedRead struct {
	s   *Store
	key loginfailure.Key
}

func (blockedRead) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_login_failures", CodeOperation: errcode.Read,
	}
}

func (blockedRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r blockedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (bool, error) {
	return r.s.blocked(ctx, tx, r.key)
}

// ownBlockedRead reads whether the second factor key of a signed-in user is blocked.
type ownBlockedRead struct {
	s   *Store
	key loginfailure.Key
}

func (r ownBlockedRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: loginfailure.ReadOwnBlockOperation(), ID: r.key.UserID.Runtime()}
}

func (ownBlockedRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r ownBlockedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bool, error) {
	return r.s.blocked(ctx, tx, r.key)
}

// blocked reads whether key is blocked, in the transaction.
func (s *Store) blocked(ctx context.Context, tx pgx.Tx, key loginfailure.Key) (bool, error) {
	switch key.Kind {
	case loginfailure.KindCredential:
		return s.q.CredentialBlocked(ctx, tx, sqlgen.CredentialBlockedParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, ClientIp: inet(key.ClientIP),
			AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	case loginfailure.KindSecondFactor:
		return s.q.SecondFactorBlocked(ctx, tx, sqlgen.SecondFactorBlockedParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	}
	return false, nil
}

// recordWrite counts one failure of a key.
type recordWrite struct {
	s   *Store
	key loginfailure.Key
}

func (w recordWrite) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	s, key := w.s, w.key
	if err := s.q.DeleteExpiredLoginFailures(ctx, tx); err != nil {
		return struct{}{}, fmt.Errorf("delete the expired counts: %w", err)
	}
	var err error
	switch key.Kind {
	case loginfailure.KindCredential:
		err = s.q.RecordCredentialFailure(ctx, tx, sqlgen.RecordCredentialFailureParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, UserID: nullUser(key.UserID), ClientIp: inet(key.ClientIP),
			BlockSeconds: s.policy.BlockDuration.Seconds(), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	case loginfailure.KindSecondFactor:
		err = s.q.RecordSecondFactorFailure(ctx, tx, sqlgen.RecordSecondFactorFailureParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP),
			BlockSeconds: s.policy.BlockDuration.Seconds(), AllowedFailCount: int32(s.policy.AllowedFailCount),
		})
	}
	return struct{}{}, err
}

// clearWrite forgets the count of a key.
type clearWrite struct {
	s   *Store
	key loginfailure.Key
}

func (w clearWrite) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	s, key := w.s, w.key
	var err error
	switch key.Kind {
	case loginfailure.KindCredential:
		err = s.q.ClearCredentialFailures(ctx, tx, sqlgen.ClearCredentialFailuresParams{
			ProviderSlug: key.ProviderSlug, LoginName: key.LoginName, ClientIp: inet(key.ClientIP),
		})
	case loginfailure.KindSecondFactor:
		err = s.q.ClearSecondFactorFailures(ctx, tx, sqlgen.ClearSecondFactorFailuresParams{
			UserID: key.UserID.UUID(), ClientIp: inet(key.ClientIP),
		})
	}
	return struct{}{}, err
}
