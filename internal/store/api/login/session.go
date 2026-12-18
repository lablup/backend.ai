package loginstore

import (
	"context"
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
	"github.com/lablup/backend.ai/internal/store/api/writepos"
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
	_, err := write(ctx, s, "write a history row", func(ctx context.Context, tx pgx.Tx) (struct{}, error) {
		policies, err := s.policies(ctx, tx)
		if err != nil {
			return struct{}{}, err
		}
		w := historyWriter{q: s.q, db: tx, policies: policies, user: h.UserID, domain: h.DomainID, ip: h.ClientIP}
		return struct{}{}, w.write(ctx, h.Result, h.FailReason, 1)
	})
	return err
}

// Complete ends a login in one transaction on the primary. A new password also records the write
// position of the user, so the next read of the user sees it.
func (s *Store) Complete(ctx context.Context, c login.Completion) (login.Completed, error) {
	done, err := write(ctx, s, "complete a login", func(ctx context.Context, tx pgx.Tx) (login.Completed, error) {
		return s.complete(ctx, tx, c)
	})
	if err != nil {
		return login.Completed{}, err
	}
	if c.NewPasswordHash != nil {
		s.pos.Record(ctx, s.env.Pools.Primary(), writepos.Written{User: c.UserID})
	}
	return done, nil
}

func (s *Store) complete(ctx context.Context, tx pgx.Tx, c login.Completion) (login.Completed, error) {
	q := s.q
	locked, err := q.LockLoginUser(ctx, tx, c.UserID)
	if err != nil {
		return login.Completed{}, err
	}
	if len(locked) == 0 {
		return login.Completed{}, login.Unauthorized(errcode.Create)
	}
	user := locked[0]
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
		if err := history.write(ctx, login.HistoryRevokedByUser, "password changed", max(1, len(revoked))); err != nil {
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
		sessions, err := s.sessions(ctx, tx, sqlgen.ListActiveLoginSessionsParams{UserID: c.UserID, Now: timestamp(c.Now)}, policies)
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
	return read(ctx, s, "list the sessions", func(ctx context.Context, tx pgx.Tx) ([]login.SessionSummary, error) {
		policies, err := s.policies(ctx, tx)
		if err != nil {
			return nil, err
		}
		return s.sessions(ctx, tx, sqlgen.ListActiveLoginSessionsParams{UserID: user, Now: timestamp(now)}, policies)
	})
}

// RevokeSession revokes the active session of a token and writes a logout history row.
func (s *Store) RevokeSession(ctx context.Context, tokenHash []byte, clientIP *netip.Addr, now time.Time) (bool, error) {
	return write(ctx, s, "revoke a session", func(ctx context.Context, tx pgx.Tx) (bool, error) {
		rows, err := s.q.RevokeLoginSessionByToken(ctx, tx, sqlgen.RevokeLoginSessionByTokenParams{TokenHash: tokenHash, Now: timestamp(now)})
		if err != nil || len(rows) == 0 {
			return false, err
		}
		user := rows[0].UserID
		domains, err := s.q.GetLoginUserDomain(ctx, tx, user)
		if err != nil {
			return false, err
		}
		policies, err := s.policies(ctx, tx)
		if err != nil {
			return false, err
		}
		history := historyWriter{q: s.q, db: tx, policies: policies, user: user, ip: clientIP}
		if len(domains) > 0 {
			history.domain = domains[0]
		}
		return true, history.write(ctx, login.HistoryLogout, "", 1)
	})
}
