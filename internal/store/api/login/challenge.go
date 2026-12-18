package loginstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
)

// IssueChallenge stores a challenge. The challenges of the same login-start cookie are removed
// first, so one login has one challenge, and so are the expired ones.
func (s *Store) IssueChallenge(ctx context.Context, c login.NewChallenge) error {
	_, err := write(ctx, s, "issue a challenge", func(ctx context.Context, tx pgx.Tx) (struct{}, error) {
		if err := s.q.DeleteExpiredLoginChallenges(ctx, tx, timestamp(c.CreatedAt)); err != nil {
			return struct{}{}, err
		}
		if err := s.q.DeleteLoginChallengesOfStartCookie(ctx, tx, c.StartCookieHash); err != nil {
			return struct{}{}, err
		}
		user := c.UserID
		return struct{}{}, s.q.CreateLoginChallenge(ctx, tx, sqlgen.CreateLoginChallengeParams{
			TokenHash: c.TokenHash, StartCookieHash: c.StartCookieHash, AuthProviderID: c.ProviderID,
			UserID: &user, Status: string(c.Status), CreatedAt: timestamp(c.CreatedAt), ExpiresAt: timestamp(c.ExpiresAt),
		})
	})
	return err
}

func challengeOf(provider entity.AuthProviderID, user *entity.UserID, status string) login.Challenge {
	return login.Challenge{Status: login.Status(status), ProviderID: provider, UserID: user}
}

// PeekChallenge reads a challenge that has not expired and belongs to the login-start cookie,
// without using it.
func (s *Store) PeekChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	r, err := read(ctx, s, "read a challenge", func(ctx context.Context, tx pgx.Tx) (found[login.Challenge], error) {
		rows, err := s.q.GetLoginChallenge(ctx, tx, sqlgen.GetLoginChallengeParams{
			TokenHash: ref.TokenHash, StartCookieHash: ref.StartCookieHash, Now: timestamp(now),
		})
		if err != nil || len(rows) == 0 {
			return found[login.Challenge]{}, err
		}
		return found[login.Challenge]{v: challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), ok: true}, nil
	})
	return r.v, r.ok, err
}

// ConsumeChallenge deletes and returns a challenge that has not expired and belongs to the
// login-start cookie. A challenge of another cookie is not found and stays.
func (s *Store) ConsumeChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	r, err := write(ctx, s, "use a challenge", func(ctx context.Context, tx pgx.Tx) (found[login.Challenge], error) {
		rows, err := s.q.ConsumeLoginChallenge(ctx, tx, sqlgen.ConsumeLoginChallengeParams{
			TokenHash: ref.TokenHash, StartCookieHash: ref.StartCookieHash, Now: timestamp(now),
		})
		if err != nil || len(rows) == 0 {
			return found[login.Challenge]{}, err
		}
		return found[login.Challenge]{v: challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), ok: true}, nil
	})
	return r.v, r.ok, err
}

// ReissueChallenge gives the newest challenge of the login-start cookie that has not expired a
// new token and a new expiry.
func (s *Store) ReissueChallenge(ctx context.Context, re login.Reissue, now time.Time) (login.Challenge, bool, error) {
	r, err := write(ctx, s, "reissue a challenge", func(ctx context.Context, tx pgx.Tx) (found[login.Challenge], error) {
		rows, err := s.q.ReissueLoginChallenge(ctx, tx, sqlgen.ReissueLoginChallengeParams{
			NewTokenHash: re.NewTokenHash, ExpiresAt: timestamp(re.ExpiresAt), StartCookieHash: re.StartCookieHash, Now: timestamp(now),
		})
		if err != nil || len(rows) == 0 {
			return found[login.Challenge]{}, err
		}
		return found[login.Challenge]{v: challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), ok: true}, nil
	})
	return r.v, r.ok, err
}
