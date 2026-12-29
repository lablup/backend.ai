package ingressgroupstore

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of an ingress group: the row, the node and the global
// scope that owns and governs it. The input is a validated one.
type createSpec struct {
	s  *Store
	in ingressgroup.CreateInput
	// cleared receives the group that lost the default mark.
	cleared *[]entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (ingressgroup.IngressGroup, error) {
	if c.in.IsDefault {
		if err := c.clearDefault(ctx, tx); err != nil {
			return ingressgroup.IngressGroup{}, err
		}
	}
	p := sqlgen.CreateIngressGroupParams{
		Name:             c.in.Name,
		Purpose:          string(c.in.Purpose),
		Network:          string(c.in.Network),
		HttpsPorts:       toColumn(c.in.Ports.HTTPS),
		TcpPorts:         toColumn(c.in.Ports.TCP),
		AllowedClientIps: c.in.AllowedClientIPs,
		IsDefault:        c.in.IsDefault,
	}
	// The column takes no NULL, which a nil slice is.
	if p.AllowedClientIps == nil {
		p.AllowedClientIps = []netip.Prefix{}
	}
	if c.in.WildcardDomain != nil {
		p.WildcardDomain = pgtype.Text{String: *c.in.WildcardDomain, Valid: true}
	}
	created, err := c.s.q.CreateIngressGroup(ctx, tx, p)
	if err != nil {
		return ingressgroup.IngressGroup{}, db.TranslateError(err, ingressgroup.Type(), errcode.Create)
	}
	return toGroup(created), nil
}

// clearDefault takes the mark from the default of the purpose. The lock makes a concurrent
// create of a default wait for this one to commit, and then see its row.
func (c createSpec) clearDefault(ctx context.Context, tx pgx.Tx) error {
	purpose := string(c.in.Purpose)
	if err := c.s.q.LockDefaultIngressGroup(ctx, tx, purpose); err != nil {
		return db.TranslateError(err, ingressgroup.Type(), errcode.Create)
	}
	ids, err := c.s.q.ClearDefaultIngressGroup(ctx, tx, purpose)
	if err != nil {
		return db.TranslateError(err, ingressgroup.Type(), errcode.Create)
	}
	for _, id := range ids {
		*c.cleared = append(*c.cleared, id.Runtime())
	}
	return nil
}

func (createSpec) Target(v ingressgroup.IngressGroup) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(ingressgroup.IngressGroup) []entity.RuntimeID {
	return []entity.RuntimeID{c.s.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

func toGroup(r sqlgen.IngressGroup) ingressgroup.IngressGroup {
	v := ingressgroup.IngressGroup{
		ID:               r.ID,
		Name:             r.Name,
		Purpose:          ingressgroup.Purpose(r.Purpose),
		Network:          ingressgroup.Network(r.Network),
		Ports:            ingressgroup.PortPool{HTTPS: fromColumn(r.HttpsPorts), TCP: fromColumn(r.TcpPorts)},
		AllowedClientIPs: r.AllowedClientIps,
		IsDefault:        r.IsDefault,
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.WildcardDomain.Valid {
		domain := r.WildcardDomain.String
		v.WildcardDomain = &domain
	}
	return v
}

// toColumn is the value of a port column: an empty array, not NULL, for no port.
func toColumn(ports []int) []int32 {
	out := make([]int32, len(ports))
	for i, p := range ports {
		out[i] = int32(p)
	}
	return out
}

func fromColumn(ports []int32) []int {
	out := make([]int, len(ports))
	for i, p := range ports {
		out[i] = int(p)
	}
	return out
}
