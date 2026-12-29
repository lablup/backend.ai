package loginstore

import (
	"context"
	"fmt"
	"log/slog"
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
	id, err := uuid.NewV7()
	if err != nil {
		return struct{}{}, fmt.Errorf("make the id of the challenge: %w", err)
	}
	carry, err := carryOf(w.c.External, w.c.Link, w.c.Carry)
	if err != nil {
		return struct{}{}, err
	}
	sealed, err := w.s.sealCarry(ctx, id, carry)
	if err != nil {
		return struct{}{}, err
	}
	return struct{}{}, w.s.q.CreateLoginChallenge(ctx, tx, sqlgen.CreateLoginChallengeParams{
		ID: id, TokenHash: w.c.TokenHash, StartCookieHash: w.c.StartCookieHash, AuthProviderID: w.c.ProviderID,
		UserID: w.c.UserID, Status: string(w.c.Status), Carry: sealed, CreatedAt: timestamp(w.c.CreatedAt), ExpiresAt: timestamp(w.c.ExpiresAt),
	})
}

// IssueRedirect stores the state of a redirect login: the challenge row of the status redirect,
// which no user is bound to yet, with the carry of the method encrypted.
func (s *Store) IssueRedirect(ctx context.Context, r login.NewRedirect) error {
	_, err := write(ctx, s, "issue a redirect", issueRedirect{s: s, r: r})
	return err
}

type issueRedirect struct {
	s *Store
	r login.NewRedirect
}

func (w issueRedirect) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	if err := w.s.q.DeleteExpiredLoginChallenges(ctx, tx, timestamp(w.r.CreatedAt)); err != nil {
		return struct{}{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return struct{}{}, err
	}
	sealed, err := w.s.sealCarry(ctx, id, w.r.Carry)
	if err != nil {
		return struct{}{}, err
	}
	return struct{}{}, w.s.q.CreateLoginChallenge(ctx, tx, sqlgen.CreateLoginChallengeParams{
		ID: id, TokenHash: w.r.StateHash, StartCookieHash: w.r.StartCookieHash, AuthProviderID: w.r.ProviderID,
		Status: string(login.StatusRedirect), Carry: sealed, CreatedAt: timestamp(w.r.CreatedAt), ExpiresAt: timestamp(w.r.ExpiresAt),
	})
}

// ConsumeRedirect deletes and returns the state of a redirect login that has not expired and
// belongs to the login-start cookie. The state of another cookie is not found and stays.
func (s *Store) ConsumeRedirect(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.RedirectState, bool, error) {
	r, err := write(ctx, s, "use a redirect", consumeRedirect{s: s, ref: ref, now: now})
	return r.v, r.ok, err
}

type consumeRedirect struct {
	s   *Store
	ref login.ChallengeRef
	now time.Time
}

func (w consumeRedirect) Write(ctx context.Context, tx pgx.Tx) (found[login.RedirectState], error) {
	rows, err := w.s.q.ConsumeLoginRedirect(ctx, tx, sqlgen.ConsumeLoginRedirectParams{
		TokenHash: w.ref.TokenHash, StartCookieHash: w.ref.StartCookieHash, Now: timestamp(w.now),
	})
	if err != nil || len(rows) == 0 {
		return found[login.RedirectState]{}, err
	}
	carry, err := w.s.openCarry(ctx, rows[0].ID, rows[0].Carry)
	if err != nil {
		return found[login.RedirectState]{}, err
	}
	return found[login.RedirectState]{v: login.RedirectState{ProviderID: rows[0].AuthProviderID, Carry: carry}, ok: true}, nil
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
	row := rows[0]
	ch, err := w.s.challengeOf(ctx, challengeRow{ID: row.ID, Provider: row.AuthProviderID, User: row.UserID, Status: row.Status, Carry: row.Carry})
	return found[login.Challenge]{v: ch, ok: err == nil}, err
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
	ch, err := w.s.challengeOf(ctx, challengeRow{ID: row.ID, Provider: row.AuthProviderID, User: row.UserID, Status: row.Status, Carry: row.Carry})
	return found[login.Challenge]{v: ch, ok: err == nil}, err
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

// RehashPassword replaces the stored hash of the password of a user when it is still Old.
func (s *Store) RehashPassword(ctx context.Context, r login.Rehash) error {
	_, err := write(ctx, s, "replace the hash of a password", rehashPassword{s: s, r: r})
	return err
}

type rehashPassword struct {
	s *Store
	r login.Rehash
}

func (w rehashPassword) Write(ctx context.Context, tx pgx.Tx) (struct{}, error) {
	return struct{}{}, w.s.q.RehashLoginUserPassword(ctx, tx, sqlgen.RehashLoginUserPasswordParams{ID: w.r.User, Password: text(&w.r.New), OldPassword: text(&w.r.Old)})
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

// RevokeSession revokes the active session of a token and writes a logout history row. It tells
// the instance the session logged in with, the identity of the user at it and what the IdP gave
// the session.
func (s *Store) RevokeSession(ctx context.Context, tokenHash []byte, clientIP *netip.Addr, now time.Time) (login.RevokedSession, error) {
	return write(ctx, s, "revoke a session", revokeSession{s: s, hash: tokenHash, ip: clientIP, now: now})
}

type revokeSession struct {
	s    *Store
	hash []byte
	ip   *netip.Addr
	now  time.Time
}

func (w revokeSession) Write(ctx context.Context, tx pgx.Tx) (login.RevokedSession, error) {
	// The user is locked before the session: the order of the end of a login, of the update of a
	// user and of the revoke of loginsession.
	owners, err := w.s.q.FindActiveLoginSessionUser(ctx, tx, sqlgen.FindActiveLoginSessionUserParams{TokenHash: w.hash, Now: timestamp(w.now)})
	if err != nil || len(owners) == 0 {
		return login.RevokedSession{}, err
	}
	user := owners[0]
	domains, err := w.s.q.LockLoginUserDomain(ctx, tx, user)
	if err != nil {
		return login.RevokedSession{}, err
	}
	rows, err := w.s.q.RevokeLoginSessionByToken(ctx, tx, sqlgen.RevokeLoginSessionByTokenParams{TokenHash: w.hash, Now: timestamp(w.now)})
	if err != nil || len(rows) == 0 {
		return login.RevokedSession{}, err
	}
	policies, err := w.s.policies(ctx, tx)
	if err != nil {
		return login.RevokedSession{}, err
	}
	history := historyWriter{q: w.s.q, db: tx, policies: policies, user: user, ip: w.ip}
	if len(domains) > 0 {
		history.domain = domains[0]
	}
	if err := history.write(ctx, login.HistoryLogout, "", 1); err != nil {
		return login.RevokedSession{}, err
	}
	return w.s.revoked(ctx, tx, rows[0])
}

// revoked tells what a method is told of the session that was revoked.
func (s *Store) revoked(ctx context.Context, tx pgx.Tx, row sqlgen.RevokeLoginSessionByTokenRow) (login.RevokedSession, error) {
	out := login.RevokedSession{Found: true, ProviderID: row.AuthProviderID}
	if row.ExternalSessionRef.Valid {
		out.SessionRef = row.ExternalSessionRef.String
	}
	if row.IDToken.Valid {
		plain, err := s.idToken.DecryptFor(ctx, row.ID, row.IDToken.String)
		if err != nil {
			// The logout goes on without the hint of the IdP: the session must end.
			slog.WarnContext(ctx, "the ID token of a session is not decrypted; the logout goes on without it", "error", err)
		} else {
			out.IDToken = plain
		}
	}
	if row.AuthProviderID == nil {
		return out, nil
	}
	ids, err := s.q.LookupUserIdentityOfUser(ctx, tx, sqlgen.LookupUserIdentityOfUserParams{AuthProviderID: *row.AuthProviderID, UserID: row.UserID})
	if err != nil {
		return login.RevokedSession{}, err
	}
	if len(ids) > 0 {
		out.Issuer, out.Subject = ids[0].Issuer, ids[0].Subject
	}
	return out, nil
}

// RevokeExternalSessions revokes the login sessions of the instance that a back-channel logout
// names: the sessions of the user of the identity whose reference is the one given, or all of its
// sessions when the reference is empty, or, when the call names no subject, the sessions of that
// reference. Each user is locked before its sessions, and each revoked session has a logout
// history row.
func (s *Store) RevokeExternalSessions(ctx context.Context, e login.ExternalLogout) (int, error) {
	return write(ctx, s, "revoke the sessions of a back-channel logout", revokeExternal{s: s, e: e})
}

type revokeExternal struct {
	s *Store
	e login.ExternalLogout
}

func (w revokeExternal) users(ctx context.Context, tx pgx.Tx) ([]entity.UserID, error) {
	provider := w.e.ProviderID
	if w.e.Subject == "" {
		return w.s.q.ListUsersOfExternalSession(ctx, tx, sqlgen.ListUsersOfExternalSessionParams{AuthProviderID: &provider, ExternalSessionRef: text(&w.e.SessionRef)})
	}
	return w.s.q.LookupUserOfIdentity(ctx, tx, sqlgen.LookupUserOfIdentityParams{AuthProviderID: provider, Issuer: w.e.Issuer, Subject: w.e.Subject})
}

func (w revokeExternal) Write(ctx context.Context, tx pgx.Tx) (int, error) {
	users, err := w.users(ctx, tx)
	if err != nil {
		return 0, err
	}
	policies, err := w.s.policies(ctx, tx)
	if err != nil {
		return 0, err
	}
	provider := w.e.ProviderID
	total := 0
	for _, user := range users {
		domains, err := w.s.q.LockLoginUserDomain(ctx, tx, user)
		if err != nil {
			return 0, err
		}
		if len(domains) == 0 {
			continue
		}
		ids, err := w.s.q.RevokeExternalLoginSessions(ctx, tx, sqlgen.RevokeExternalLoginSessionsParams{UserID: user, AuthProviderID: &provider, ExternalSessionRef: w.e.SessionRef})
		if err != nil {
			return 0, err
		}
		history := historyWriter{q: w.s.q, db: tx, policies: policies, user: user, domain: domains[0]}
		if err := history.write(ctx, login.HistoryLogout, "back-channel logout of the IdP", len(ids)); err != nil {
			return 0, err
		}
		total += len(ids)
	}
	return total, nil
}

// Complete ends a login in one transaction on the primary as a pipeline.WriteAsLogin. The record
// names the user, so the pipeline records the write position of the user, and a new password has
// the audit entry of the update of the user.
func (s *Store) Complete(ctx context.Context, c login.Completion) (login.Completed, error) {
	return writeLogin(ctx, s, "complete a login", completion{s: s, c: c})
}

// newSession makes the row of the session of a login: its id is made here, so the ID token can
// be encrypted for the row.
func (s *Store) newSession(ctx context.Context, c login.Completion) (sqlgen.CreateLoginSessionParams, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return sqlgen.CreateLoginSessionParams{}, err
	}
	p := sqlgen.CreateLoginSessionParams{
		ID: id, UserID: c.UserID, TokenHash: c.SessionTokenHash, CreatedAt: timestamp(c.Now), ExpiresAt: timestamp(c.SessionExpiresAt), ClientIp: inet(c.ClientIP),
	}
	if c.External.SessionRef != "" {
		p.ExternalSessionRef = pgtype.Text{String: c.External.SessionRef, Valid: true}
	}
	if c.External.IDToken != "" {
		enc, err := s.idToken.EncryptFor(ctx, id, c.External.IDToken)
		if err != nil {
			return sqlgen.CreateLoginSessionParams{}, fmt.Errorf("encrypt the ID token of a session: %w", err)
		}
		p.IDToken = pgtype.Text{String: enc, Valid: true}
	}
	return p, nil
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
	params, err := s.newSession(ctx, c)
	if err != nil {
		return login.Completed{}, err
	}
	params.AuthProviderID = &provider
	if err := q.CreateLoginSession(ctx, tx, params); err != nil {
		return login.Completed{}, err
	}
	if err := history.write(ctx, login.HistorySuccess, "", 1); err != nil {
		return login.Completed{}, err
	}
	return login.Completed{Created: true}, nil
}
