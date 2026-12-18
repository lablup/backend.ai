package loginstore

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// IssueChallenge stores a challenge. The challenges of the same login-start cookie are removed
// first, so one login has one challenge, and so are the expired ones.
func (s *Store) IssueChallenge(ctx context.Context, c login.NewChallenge) error {
	_, err := pipeline.WriteAsWorker(ctx, s.env, issueChallenge{s: s, c: c})
	if err != nil {
		return fmt.Errorf("login store: issue a challenge: %w", err)
	}
	return nil
}

type issueChallenge struct {
	s *Store
	c login.NewChallenge
}

func (w issueChallenge) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	if err := w.s.q.DeleteExpiredLoginChallenges(ctx, tx, timestamp(w.c.CreatedAt)); err != nil {
		return struct{}{}, err
	}
	if err := w.s.q.DeleteLoginChallengesOfStartCookie(ctx, tx, w.c.StartCookieHash); err != nil {
		return struct{}{}, err
	}
	user := w.c.UserID
	return struct{}{}, w.s.q.CreateLoginChallenge(ctx, tx, sqlgen.CreateLoginChallengeParams{
		TokenHash: w.c.TokenHash, StartCookieHash: w.c.StartCookieHash, AuthProviderID: w.c.ProviderID,
		UserID: &user, Status: string(w.c.Status), CreatedAt: timestamp(w.c.CreatedAt), ExpiresAt: timestamp(w.c.ExpiresAt),
	})
}

func challengeOf(provider entity.AuthProviderID, user *entity.UserID, status string) login.Challenge {
	return login.Challenge{Status: login.Status(status), ProviderID: provider, UserID: user}
}

// PeekChallenge reads a challenge that has not expired and belongs to the login-start cookie,
// without using it.
func (s *Store) PeekChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	rows, err := s.q.GetLoginChallenge(ctx, s.pools.Primary(), sqlgen.GetLoginChallengeParams{
		TokenHash: ref.TokenHash, StartCookieHash: ref.StartCookieHash, Now: timestamp(now),
	})
	if err != nil {
		return login.Challenge{}, false, fmt.Errorf("login store: read a challenge: %w", err)
	}
	if len(rows) == 0 {
		return login.Challenge{}, false, nil
	}
	return challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), true, nil
}

// ConsumeChallenge deletes and returns a challenge that has not expired and belongs to the
// login-start cookie. A challenge of another cookie is not found and stays.
func (s *Store) ConsumeChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	rows, err := s.q.ConsumeLoginChallenge(ctx, s.pools.Primary(), sqlgen.ConsumeLoginChallengeParams{
		TokenHash: ref.TokenHash, StartCookieHash: ref.StartCookieHash, Now: timestamp(now),
	})
	if err != nil {
		return login.Challenge{}, false, fmt.Errorf("login store: use a challenge: %w", err)
	}
	if len(rows) == 0 {
		return login.Challenge{}, false, nil
	}
	return challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), true, nil
}

// ReissueChallenge gives the newest challenge of the login-start cookie that has not expired a
// new token and a new expiry.
func (s *Store) ReissueChallenge(ctx context.Context, r login.Reissue, now time.Time) (login.Challenge, bool, error) {
	rows, err := s.q.ReissueLoginChallenge(ctx, s.pools.Primary(), sqlgen.ReissueLoginChallengeParams{
		NewTokenHash: r.NewTokenHash, ExpiresAt: timestamp(r.ExpiresAt), StartCookieHash: r.StartCookieHash, Now: timestamp(now),
	})
	if err != nil {
		return login.Challenge{}, false, fmt.Errorf("login store: reissue a challenge: %w", err)
	}
	if len(rows) == 0 {
		return login.Challenge{}, false, nil
	}
	return challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), true, nil
}
