package clientipmaskingstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/clientipmasking/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toPolicy(r sqlgen.ClientIpMaskingPolicy) clientipmasking.Policy {
	return clientipmasking.Policy{
		ID:         r.ID,
		TargetType: clientipmasking.Target(r.TargetType),
		Mode:       clientipmasking.Mode(r.Mode),
		IPv4Prefix: prefixOf(r.Ipv4Prefix),
		IPv6Prefix: prefixOf(r.Ipv6Prefix),
		CreatedAt:  r.CreatedAt.Time,
		UpdatedAt:  r.UpdatedAt.Time,
	}
}

func prefixOf(v pgtype.Int2) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int16)
	return &n
}

func int2(v *int) pgtype.Int2 {
	if v == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*v), Valid: true}
}

// createSpec is the row.EntityCreator of a policy: the row and the node created in the global
// scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     clientipmasking.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (clientipmasking.Policy, error) {
	created, err := c.q.CreateClientIPMaskingPolicy(ctx, tx, sqlgen.CreateClientIPMaskingPolicyParams{
		TargetType: string(c.in.TargetType),
		Mode:       string(c.in.Mode),
		Ipv4Prefix: int2(c.in.IPv4Prefix),
		Ipv6Prefix: int2(c.in.IPv6Prefix),
	})
	if err != nil {
		return clientipmasking.Policy{}, db.TranslateError(err, clientipmasking.Type(), errcode.Create)
	}
	return toPolicy(created), nil
}

func (createSpec) Target(v clientipmasking.Policy) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(clientipmasking.Policy) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ClientIPMaskingPolicyID
	in clientipmasking.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[clientipmasking.Policy], error) {
	p := sqlgen.UpdateClientIPMaskingPolicyParams{
		ID:              u.id,
		ClearIpv4Prefix: u.in.IPv4Prefix.IsNull(),
		ClearIpv6Prefix: u.in.IPv6Prefix.IsNull(),
	}
	if m, ok := u.in.Mode.Get(); ok {
		p.Mode = pgtype.Text{String: string(m), Valid: true}
	}
	if n, ok := u.in.IPv4Prefix.Get(); ok {
		p.Ipv4Prefix = int2(&n)
	}
	if n, ok := u.in.IPv6Prefix.Get(); ok {
		p.Ipv6Prefix = int2(&n)
	}
	r, found, err := db.Optional(u.q.UpdateClientIPMaskingPolicy(ctx, tx, p))
	if err != nil {
		return row.Updated[clientipmasking.Policy]{}, db.TranslateError(err, clientipmasking.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[clientipmasking.Policy]{}, nil
	}
	return row.Updated[clientipmasking.Policy]{Value: toPolicy(sqlgen.ClientIpMaskingPolicy(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a policy. Nothing refuses a purge.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ClientIPMaskingPolicyID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeClientIPMaskingPolicy(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, clientipmasking.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
