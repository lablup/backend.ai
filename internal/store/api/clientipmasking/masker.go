package clientipmaskingstore

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/clientipmasking/internal/sqlgen"
)

// AuditMasker is the audit.Masker of the API server: it masks the client address of an audit
// record by the client IP masking policy of the audit logs, else the default one.
type AuditMasker struct {
	q *sqlgen.Queries
}

// NewAuditMasker returns the AuditMasker.
func NewAuditMasker() *AuditMasker { return &AuditMasker{q: sqlgen.New()} }

// Mask reads the policies in tx and returns the address to store, nil when the policy drops it.
func (m *AuditMasker) Mask(ctx context.Context, tx pgx.Tx, addr netip.Addr) (*string, error) {
	rows, err := m.q.ListAuditMaskingPolicies(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("read the client IP masking policies: %w", err)
	}
	policies := make([]clientipmasking.Policy, len(rows))
	for i, r := range rows {
		policies[i] = clientipmasking.Policy{TargetType: clientipmasking.Target(r.TargetType), Mode: clientipmasking.Mode(r.Mode)}
		if r.Ipv4Prefix.Valid {
			n := int(r.Ipv4Prefix.Int16)
			policies[i].IPv4Prefix = &n
		}
		if r.Ipv6Prefix.Valid {
			n := int(r.Ipv6Prefix.Int16)
			policies[i].IPv6Prefix = &n
		}
	}
	return clientipmasking.MaskWrite(policies, clientipmasking.TargetAuditLogs, addr), nil
}
