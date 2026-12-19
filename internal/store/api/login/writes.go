package loginstore

import (
	"context"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// IssueChallenge stores a challenge. The challenges of the same login-start cookie are removed
// first, so one login has one challenge, and so are the expired ones.
func (s *Store) IssueChallenge(ctx context.Context, c login.NewChallenge) error {
	_, err := write(ctx, s, "issue a challenge", issueChallenge{s: s, c: c})
	return err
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
	id, err := uuid.NewV7()
	if err != nil {
		return struct{}{}, err
	}
	var carry pgtype.Text
	if w.c.Carry != "" {
		stored, err := w.s.carry.EncryptFor(ctx, id, w.c.Carry)
		if err != nil {
			return struct{}{}, err
		}
		carry = pgtype.Text{String: stored, Valid: true}
	}
	return struct{}{}, w.s.q.CreateLoginChallenge(ctx, tx, sqlgen.CreateLoginChallengeParams{
		ID: id, Carry: carry, TokenHash: w.c.TokenHash, StartCookieHash: w.c.StartCookieHash, AuthProviderID: w.c.ProviderID,
		UserID: &user, Status: string(w.c.Status), CreatedAt: timestamp(w.c.CreatedAt), ExpiresAt: timestamp(w.c.ExpiresAt),
	})
}

// ConsumeChallenge deletes and returns a challenge that has not expired and belongs to the
// login-start cookie. A challenge of another cookie is not found and stays.
func (s *Store) ConsumeChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	r, err := write(ctx, s, "use a challenge", consumeChallenge{s: s, ref: ref, now: now})
	return r.v, r.ok, err
}

type consumeChallenge struct {
	s   *Store
	ref login.ChallengeRef
	now time.Time
}

func (w consumeChallenge) Write(ctx context.Context, tx pgx.Tx) (found[login.Challenge], error) {
	rows, err := w.s.q.ConsumeLoginChallenge(ctx, tx, sqlgen.ConsumeLoginChallengeParams{
		TokenHash: w.ref.TokenHash, StartCookieHash: w.ref.StartCookieHash, Now: timestamp(w.now),
	})
	if err != nil || len(rows) == 0 {
		return found[login.Challenge]{}, err
	}
	return found[login.Challenge]{v: challengeOf(rows[0].AuthProviderID, rows[0].UserID, rows[0].Status), ok: true}, nil
}

// ReissueChallenge gives the newest challenge of the login-start cookie that has not expired a
// new token and a new expiry.
func (s *Store) ReissueChallenge(ctx context.Context, re login.Reissue, now time.Time) (login.Challenge, bool, error) {
	r, err := write(ctx, s, "reissue a challenge", reissueChallenge{s: s, re: re, now: now})
	return r.v, r.ok, err
}

type reissueChallenge struct {
	s   *Store
	re  login.Reissue
	now time.Time
}

func (w reissueChallenge) Write(ctx context.Context, tx pgx.Tx) (found[login.Challenge], error) {
	rows, err := w.s.q.ReissueLoginChallenge(ctx, tx, sqlgen.ReissueLoginChallengeParams{
		NewTokenHash: w.re.NewTokenHash, ExpiresAt: timestamp(w.re.ExpiresAt), StartCookieHash: w.re.StartCookieHash, Now: timestamp(w.now),
	})
	if err != nil || len(rows) == 0 {
		return found[login.Challenge]{}, err
	}
	row := rows[0]
	c, err := w.s.challengeWithCarry(ctx, row.ID, challengeOf(row.AuthProviderID, row.UserID, row.Status), row.Carry)
	if err != nil {
		return found[login.Challenge]{}, err
	}
	return found[login.Challenge]{v: c, ok: true}, nil
}

// RecordHistory writes one login history row.
func (s *Store) RecordHistory(ctx context.Context, h login.History) error {
	_, err := write(ctx, s, "write a history row", recordHistory{s: s, h: h})
	return err
}

type recordHistory struct {
	s *Store
	h login.History
}

func (w recordHistory) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	policies, err := w.s.policies(ctx, tx)
	if err != nil {
		return struct{}{}, err
	}
	hw := historyWriter{q: w.s.q, db: tx, policies: policies, user: w.h.UserID, domain: w.h.DomainID, ip: w.h.ClientIP}
	return struct{}{}, hw.write(ctx, w.h.Result, w.h.FailReason, 1)
}

// TouchSession records the last access of an active session at now unless it was recorded in the
// last minInterval.
func (s *Store) TouchSession(ctx context.Context, id entity.LoginSessionID, now time.Time, minInterval time.Duration) error {
	_, err := write(ctx, s, "record the access of a session", touchSession{s: s, id: id, now: now, min: minInterval})
	return err
}

type touchSession struct {
	s   *Store
	id  entity.LoginSessionID
	now time.Time
	min time.Duration
}

func (w touchSession) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	return struct{}{}, w.s.q.TouchLoginSession(ctx, tx, sqlgen.TouchLoginSessionParams{
		Now: timestamp(w.now), ID: w.id.UUID(), Before: timestamp(w.now.Add(-w.min)),
	})
}

// RevokeSession revokes the active session of a token and writes a logout history row.
func (s *Store) RevokeSession(ctx context.Context, tokenHash []byte, clientIP *netip.Addr, now time.Time) (bool, error) {
	return write(ctx, s, "revoke a session", revokeSession{s: s, hash: tokenHash, ip: clientIP, now: now})
}

type revokeSession struct {
	s    *Store
	hash []byte
	ip   *netip.Addr
	now  time.Time
}

func (w revokeSession) Write(ctx context.Context, tx pgx.Tx) (bool, error) {
	// The user is locked before the session: the order of the end of a login, of the update of a
	// user and of the revoke of loginsession.
	owners, err := w.s.q.FindActiveLoginSessionUser(ctx, tx, sqlgen.FindActiveLoginSessionUserParams{TokenHash: w.hash, Now: timestamp(w.now)})
	if err != nil || len(owners) == 0 {
		return false, err
	}
	user := owners[0]
	domains, err := w.s.q.LockLoginUserDomain(ctx, tx, user)
	if err != nil {
		return false, err
	}
	rows, err := w.s.q.RevokeLoginSessionByToken(ctx, tx, sqlgen.RevokeLoginSessionByTokenParams{TokenHash: w.hash, Now: timestamp(w.now)})
	if err != nil || len(rows) == 0 {
		return false, err
	}
	policies, err := w.s.policies(ctx, tx)
	if err != nil {
		return false, err
	}
	history := historyWriter{q: w.s.q, db: tx, policies: policies, user: user, ip: w.ip}
	if len(domains) > 0 {
		history.domain = domains[0]
	}
	return true, history.write(ctx, login.HistoryLogout, "", 1)
}

// Complete ends a login in one transaction on the primary as a pipeline.WriteAsLogin. The record
// names the user, so the pipeline records the write position of the user, and a new password has
// the audit entry of the update of the user.
func (s *Store) Complete(ctx context.Context, c login.Completion) (login.Completed, error) {
	return writeLogin(ctx, s, "complete a login", completion{s: s, c: c})
}

type completion struct {
	s *Store
	c login.Completion
}

// Record names the user of the login and, for a new password, the update of the user: the entry of
// the change of the user a login made.
func (w completion) Record(v login.Completed) pipeline.LoginRecord {
	rec := pipeline.LoginRecord{User: w.c.UserID}
	if v.UserGone {
		return pipeline.LoginRecord{}
	}
	if w.c.NewPasswordHash != nil {
		rec.Audits = []pipeline.LoginAudit{{
			Operation: user.UpdateOperation().Operation,
			Kind:      audit.KindSingleEntity,
			Targets:   []entity.RuntimeID{w.c.UserID.Runtime()},
			Detail:    "password changed by the login",
		}}
	}
	return rec
}

func (w completion) Write(ctx context.Context, tx pgx.Tx) (login.Completed, error) {
	s, c := w.s, w.c
	q := s.q
	locked, err := q.LockLoginUser(ctx, tx, c.UserID)
	if err != nil {
		return login.Completed{}, err
	}
	if len(locked) == 0 {
		return login.Completed{UserGone: true}, nil
	}
	user := locked[0]
	if user.MaxConcurrentLogins.Valid && user.MaxConcurrentLogins.Int32 <= 0 {
		return login.Completed{NoLoginAllowed: true}, nil
	}
	policies, err := s.policies(ctx, tx)
	if err != nil {
		return login.Completed{}, err
	}
	history := historyWriter{q: q, db: tx, policies: policies, user: c.UserID, domain: user.DomainID, ip: c.ClientIP}
	if c.NewPasswordHash != nil {
		if err := q.SetLoginUserPassword(ctx, tx, sqlgen.SetLoginUserPasswordParams{ID: c.UserID, Password: text(c.NewPasswordHash)}); err != nil {
			return login.Completed{}, err
		}
		revoked, err := q.RevokeLoginSessionsOfUser(ctx, tx, c.UserID)
		if err != nil {
			return login.Completed{}, err
		}
		if err := history.write(ctx, login.HistoryRevokedByUser, "", len(revoked)); err != nil {
			return login.Completed{}, err
		}
	}
	if len(c.EndSessionIDs) > 0 {
		ids := make([]uuid.UUID, len(c.EndSessionIDs))
		for i, id := range c.EndSessionIDs {
			ids[i] = id.UUID()
		}
		ended, err := q.EndLoginSessionsOfUser(ctx, tx, sqlgen.EndLoginSessionsOfUserParams{UserID: c.UserID, Ids: ids})
		if err != nil {
			return login.Completed{}, err
		}
		if err := history.write(ctx, login.HistoryEvicted, "ended at the limit of concurrent logins", len(ended)); err != nil {
			return login.Completed{}, err
		}
	}
	active, err := q.CountActiveLoginSessions(ctx, tx, sqlgen.CountActiveLoginSessionsParams{UserID: c.UserID, Now: timestamp(c.Now)})
	if err != nil {
		return login.Completed{}, err
	}
	facts := login.Facts{ID: c.UserID}
	if user.MaxConcurrentLogins.Valid {
		limit := user.MaxConcurrentLogins.Int32
		facts.MaxConcurrentLogins = &limit
	}
	if facts.AtLimit(int(active)) {
		sessions, err := s.sessions(ctx, tx, sqlgen.ListActiveLoginSessionsParams{UserID: c.UserID, Now: timestamp(c.Now)}, policies)
		if err != nil {
			return login.Completed{}, err
		}
		return login.Completed{Sessions: sessions}, nil
	}
	provider := c.ProviderID
	err = q.CreateLoginSession(ctx, tx, sqlgen.CreateLoginSessionParams{
		UserID: c.UserID, TokenHash: c.SessionTokenHash, CreatedAt: timestamp(c.Now), ExpiresAt: timestamp(c.SessionExpiresAt), AuthProviderID: &provider, ClientIp: inet(c.ClientIP),
	})
	if err != nil {
		return login.Completed{}, err
	}
	if err := history.write(ctx, login.HistorySuccess, "", 1); err != nil {
		return login.Completed{}, err
	}
	return login.Completed{Created: true}, nil
}
