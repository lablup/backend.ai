package ingressclaim

import (
	"bytes"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// ingressGatewayType is the entity type of an ingress gateway.
const ingressGatewayType entity.Type = "ingress_gateway"

// gatewaySync names the ingresses whose frontends the transaction changed.
type gatewaySync struct {
	ingresses []uuid.UUID
	// created says the transaction creates the ingresses.
	created bool
}

// syncGateways puts each ingress in the scope of the ingress gateways its frontends use and takes
// it out of the others (ListClaimGatewayChanges). The other scopes of an ingress stay. Every
// change of the frontends or the previous addresses calls it after its writes, under the locks
// that order it with the other writers of the ingress. An ingress that is gone is skipped.
func (w *Writer) syncGateways(ctx context.Context, tx pgx.Tx, s gatewaySync) error {
	if len(s.ingresses) == 0 {
		return nil
	}
	slices.SortFunc(s.ingresses, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	changes, err := w.q.ListClaimGatewayChanges(ctx, tx, slices.Compact(s.ingresses))
	if err != nil {
		return db.TranslateError(err, ingressType, errcode.Update)
	}
	for _, c := range changes {
		m := row.Membership{
			Entity: ingressID(c.IngressID),
			Scopes: []entity.RuntimeID{{Type: ingressGatewayType, UUID: c.IngressGatewayID}},
		}
		write := row.RemoveMembershipIn
		if c.Added {
			write, m.Created = row.AddMembershipIn, s.created
		}
		if err := write(ctx, w.graph, tx, m); err != nil {
			return err
		}
	}
	return nil
}
