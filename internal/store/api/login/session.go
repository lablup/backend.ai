package loginstore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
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
