package workeridentityrecheck

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/identityrecheck"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/identityrecheck/internal/sqlgen"
)

// extensionKind is the entity kind of the enabled states of the login method kinds in
// entity_extensions.
const extensionKind = "auth_provider"

// Store keeps the rechecks. Build it with New.
type Store struct {
	pool          *pgxpool.Pool
	q             *sqlgen.Queries
	refreshToken  *secretcol.Column
	providerToken *secretcol.Column
}

// New returns a Store on the primary pool. secrets decrypts the refresh token of an identity and
// the secret of an instance.
func New(pool *pgxpool.Pool, secrets *secret.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("worker identity recheck store: pool is required")
	}
	refresh, err := secretcol.NewRowBound(secrets, schema.UserIdentitiesRefreshToken)
	if err != nil {
		return nil, fmt.Errorf("worker identity recheck store: %w", err)
	}
	provider, err := secretcol.New(secrets, schema.AuthProvidersSecret)
	if err != nil {
		return nil, fmt.Errorf("worker identity recheck store: %w", err)
	}
	return &Store{pool: pool, q: sqlgen.New(), refreshToken: refresh, providerToken: provider}, nil
}

// Claim takes at most limit identities of the kinds whose last recheck is older than interval.
// An identity whose token or instance secret cannot be decrypted is left out and reported in the
// error, joined; the others are returned.
func (s *Store) Claim(ctx context.Context, kinds []string, interval time.Duration, limit int) ([]identityrecheck.Target, error) {
	rows, err := s.q.ClaimIdentities(ctx, s.pool, sqlgen.ClaimIdentitiesParams{
		Kinds: kinds, IntervalSeconds: interval.Seconds(), ExtensionKind: extensionKind, Lim: int32(min(limit, math.MaxInt32)),
	})
	if err != nil {
		return nil, fmt.Errorf("claim the identities to recheck: %w", err)
	}
	var errs []error
	out := make([]identityrecheck.Target, 0, len(rows))
	for _, r := range rows {
		t := identityrecheck.Target{
			ID: r.ID, UserID: r.UserID, ProviderID: r.AuthProviderID, Kind: r.Kind, Slug: r.Slug, Settings: r.Settings,
			Issuer: r.Issuer, Subject: r.Subject, Unavailable: int(r.RecheckUnavailableCount),
		}
		if r.Secret.Valid {
			plain, err := s.providerToken.Decrypt(ctx, r.Secret.String)
			if err != nil {
				errs = append(errs, fmt.Errorf("decrypt the secret of the login method %s: %w", r.Slug, err))
				continue
			}
			t.Secret = []byte(plain)
		}
		if r.RefreshToken.Valid {
			plain, err := s.refreshToken.DecryptFor(ctx, r.ID, r.RefreshToken.String)
			if err != nil {
				errs = append(errs, fmt.Errorf("decrypt the refresh token of the identity %s: %w", r.ID, err))
				continue
			}
			stored := r.RefreshToken.String
			t.RefreshToken, t.StoredToken = plain, &stored
		}
		out = append(out, t)
	}
	return out, errors.Join(errs...)
}

// Confirm resets the count of unavailable answers of the identity.
func (s *Store) Confirm(ctx context.Context, t identityrecheck.Target) error {
	if err := s.q.ConfirmIdentity(ctx, s.pool, t.ID); err != nil {
		return fmt.Errorf("confirm the identity %s: %w", t.ID, err)
	}
	return nil
}

// CountUnavailable adds one to the count of unavailable answers and returns the new count.
func (s *Store) CountUnavailable(ctx context.Context, t identityrecheck.Target) (int, error) {
	n, err := s.q.CountUnavailable(ctx, s.pool, t.ID)
	if err != nil {
		return 0, fmt.Errorf("count the unavailable answer of the identity %s: %w", t.ID, err)
	}
	return int(n), nil
}

// ReplaceToken stores token as the refresh token of the identity and resets the count, only while
// the stored token is still the one Claim read. It reports whether it replaced it.
func (s *Store) ReplaceToken(ctx context.Context, t identityrecheck.Target, token string) (bool, error) {
	enc, err := s.refreshToken.EncryptFor(ctx, t.ID, token)
	if err != nil {
		return false, fmt.Errorf("encrypt the refresh token of the identity %s: %w", t.ID, err)
	}
	old := pgtype.Text{}
	if t.StoredToken != nil {
		old = pgtype.Text{String: *t.StoredToken, Valid: true}
	}
	n, err := s.q.ReplaceRefreshToken(ctx, s.pool, sqlgen.ReplaceRefreshTokenParams{NewToken: pgtype.Text{String: enc, Valid: true}, ID: t.ID, OldToken: old})
	if err != nil {
		return false, fmt.Errorf("replace the refresh token of the identity %s: %w", t.ID, err)
	}
	return n > 0, nil
}

// Revoke revokes the active login sessions and the tokens (CLI and personal) of the user of the
// identity, writes one revoked_by_admin history row for each session and resets the count. The
// user row is locked first, then the sessions, then the tokens.
func (s *Store) Revoke(ctx context.Context, t identityrecheck.Target, reason string) (identityrecheck.Revoked, error) {
	var out identityrecheck.Revoked
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		domains, err := s.q.LockUserForRevoke(ctx, tx, t.UserID)
		if err != nil {
			return fmt.Errorf("lock the user %s: %w", t.UserID, err)
		}
		if len(domains) == 0 {
			return nil
		}
		n, err := s.q.RevokeUserSessions(ctx, tx, t.UserID)
		if err != nil {
			return fmt.Errorf("revoke the login sessions of the user %s: %w", t.UserID, err)
		}
		m, err := s.q.RevokeUserTokens(ctx, tx, t.UserID)
		if err != nil {
			return fmt.Errorf("revoke the tokens of the user %s: %w", t.UserID, err)
		}
		if n > 0 {
			err := s.q.InsertRevokedHistory(ctx, tx, sqlgen.InsertRevokedHistoryParams{UserID: t.UserID, DomainID: &domains[0], Reason: reason, Count: int32(min(n, math.MaxInt32))})
			if err != nil {
				return fmt.Errorf("write the history of the revoked sessions of the user %s: %w", t.UserID, err)
			}
		}
		if err := s.q.ResetIdentityCount(ctx, tx, t.ID); err != nil {
			return fmt.Errorf("reset the count of the identity %s: %w", t.ID, err)
		}
		out = identityrecheck.Revoked{Sessions: int(n), Tokens: int(m)}
		return nil
	})
	return out, err
}
