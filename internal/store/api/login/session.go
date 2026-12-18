package loginstore

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// policies reads the client IP masking policies of the login history: the one of the history and
// the default one.
func (s *Store) policies(ctx context.Context, db sqlgen.DBTX) ([]clientipmasking.Policy, error) {
	rows, err := s.q.ListLoginHistoryMaskingPolicies(ctx, db)
	if err != nil {
		return nil, err
	}
	out := make([]clientipmasking.Policy, len(rows))
	for i, r := range rows {
		out[i] = clientipmasking.Policy{TargetType: clientipmasking.Target(r.TargetType), Mode: clientipmasking.Mode(r.Mode)}
		if r.Ipv4Prefix.Valid {
			n := int(r.Ipv4Prefix.Int16)
			out[i].IPv4Prefix = &n
		}
		if r.Ipv6Prefix.Valid {
			n := int(r.Ipv6Prefix.Int16)
			out[i].IPv6Prefix = &n
		}
	}
	return out, nil
}

// masked returns the address as the history stores it, nil when nothing is stored.
func masked(policies []clientipmasking.Policy, addr *netip.Addr) *string {
	if addr == nil {
		return nil
	}
	return clientipmasking.MaskWrite(policies, clientipmasking.TargetLoginHistory, *addr)
}

func text(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// historyWriter writes the history rows of one login on a database handle with the masking
// policies already read.
type historyWriter struct {
	q        *sqlgen.Queries
	db       sqlgen.DBTX
	policies []clientipmasking.Policy
	user     entity.UserID
	domain   entity.DomainID
	ip       *netip.Addr
}

func (h historyWriter) write(ctx context.Context, result login.HistoryResult, reason string, n int) error {
	if n == 0 {
		return nil
	}
	domain := h.domain
	var failReason *string
	if reason != "" {
		failReason = &reason
	}
	return h.q.InsertLoginHistoryRows(ctx, h.db, sqlgen.InsertLoginHistoryRowsParams{
		UserID: h.user, DomainID: &domain, Result: string(result), FailReason: text(failReason),
		ClientIp: text(masked(h.policies, inet(h.ip))), Count: int32(n),
	})
}

// RecordHistory writes one login history row.
func (s *Store) RecordHistory(ctx context.Context, h login.History) error {
	pool := s.pools.Primary()
	policies, err := s.policies(ctx, pool)
	if err != nil {
		return fmt.Errorf("login store: read the masking policies: %w", err)
	}
	w := historyWriter{q: s.q, db: pool, policies: policies, user: h.UserID, domain: h.DomainID, ip: h.ClientIP}
	if err := w.write(ctx, h.Result, h.FailReason, 1); err != nil {
		return fmt.Errorf("login store: write a history row: %w", err)
	}
	return nil
}

// Complete ends a login in one transaction on the primary.
func (s *Store) Complete(ctx context.Context, c login.Completion) (login.Completed, error) {
	done, err := pipeline.WriteAsWorker(ctx, s.env, complete{s: s, c: c})
	if err != nil {
		return login.Completed{}, fmt.Errorf("login store: complete a login: %w", err)
	}
	return done, nil
}

type complete struct {
	s *Store
	c login.Completion
}

func (w complete) Write(ctx context.Context, tx pgx.Tx) (login.Completed, error) {
	q, c := w.s.q, w.c
	locked, err := q.LockLoginUser(ctx, tx, c.UserID)
	if err != nil {
		return login.Completed{}, err
	}
	if len(locked) == 0 {
		return login.Completed{}, login.Unauthorized(errcode.Create)
	}
	user := locked[0]
	policies, err := w.s.policies(ctx, tx)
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
		if err := history.write(ctx, login.HistoryRevokedByUser, "password changed", len(revoked)); err != nil {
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
	if user.MaxConcurrentLogins.Valid && active >= int64(user.MaxConcurrentLogins.Int32) {
		sessions, err := w.s.sessions(ctx, tx, sqlgen.ListActiveLoginSessionsParams{UserID: c.UserID, Now: timestamp(c.Now)}, policies)
		if err != nil {
			return login.Completed{}, err
		}
		return login.Completed{Sessions: sessions}, nil
	}
	provider := c.ProviderID
	err = q.CreateLoginSession(ctx, tx, sqlgen.CreateLoginSessionParams{
		UserID: c.UserID, TokenHash: c.SessionTokenHash, ExpiresAt: timestamp(c.SessionExpiresAt), AuthProviderID: &provider, ClientIp: inet(c.ClientIP),
	})
	if err != nil {
		return login.Completed{}, err
	}
	if err := history.write(ctx, login.HistorySuccess, "", 1); err != nil {
		return login.Completed{}, err
	}
	return login.Completed{Created: true}, nil
}

// sessions lists the active sessions of a user with the client address masked.
func (s *Store) sessions(ctx context.Context, db sqlgen.DBTX, p sqlgen.ListActiveLoginSessionsParams, policies []clientipmasking.Policy) ([]login.SessionSummary, error) {
	rows, err := s.q.ListActiveLoginSessions(ctx, db, p)
	if err != nil {
		return nil, err
	}
	out := make([]login.SessionSummary, len(rows))
	for i, r := range rows {
		out[i] = login.SessionSummary{
			ID: sessionID(r.ID), ClientType: textPtr(r.ClientType), ClientIP: masked(policies, r.ClientIp),
			CreatedAt: r.CreatedAt.Time, LastAccessedAt: timePtr(r.LastAccessedAt),
		}
	}
	return out, nil
}

// ActiveSessions lists the active sessions of the user, the newest first. The client address is
// masked as the history masks it.
func (s *Store) ActiveSessions(ctx context.Context, user entity.UserID, now time.Time) ([]login.SessionSummary, error) {
	pool := s.pools.Primary()
	policies, err := s.policies(ctx, pool)
	if err != nil {
		return nil, fmt.Errorf("login store: read the masking policies: %w", err)
	}
	out, err := s.sessions(ctx, pool, sqlgen.ListActiveLoginSessionsParams{UserID: user, Now: timestamp(now)}, policies)
	if err != nil {
		return nil, fmt.Errorf("login store: list the sessions: %w", err)
	}
	return out, nil
}

// RevokeSession revokes the active session of a token and writes a logout history row.
func (s *Store) RevokeSession(ctx context.Context, tokenHash []byte, clientIP *netip.Addr, now time.Time) (bool, error) {
	ok, err := pipeline.WriteAsWorker(ctx, s.env, revokeSession{s: s, hash: tokenHash, ip: clientIP, now: now})
	if err != nil {
		return false, fmt.Errorf("login store: revoke a session: %w", err)
	}
	return ok, nil
}

type revokeSession struct {
	s    *Store
	hash []byte
	ip   *netip.Addr
	now  time.Time
}

func (w revokeSession) Write(ctx context.Context, tx pgx.Tx) (bool, error) {
	rows, err := w.s.q.RevokeLoginSessionByToken(ctx, tx, sqlgen.RevokeLoginSessionByTokenParams{TokenHash: w.hash, Now: timestamp(w.now)})
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	user := rows[0].UserID
	domains, err := w.s.q.GetLoginUserDomain(ctx, tx, user)
	if err != nil {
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
