package ingressclaim

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// PendResourceGroup makes the frontends of the sessions and the deployments of the resource group
// pending, the releasing ones left as they are, and syncs the ingress gateway scopes of their
// ingresses. The write that gives the group its first cluster calls it after that write, under the
// lock of the group.
func (w *Writer) PendResourceGroup(ctx context.Context, tx pgx.Tx, group uuid.UUID) error {
	rows, err := w.q.ListClaimResourceGroupFrontends(ctx, tx, group)
	if err != nil {
		return db.TranslateError(err, ingressType, errcode.Update)
	}
	if len(rows) == 0 {
		return nil
	}
	frontends := make([]uuid.UUID, len(rows))
	ingresses := make([]uuid.UUID, len(rows))
	targets := map[string][]uuid.UUID{}
	for i, r := range rows {
		frontends[i], ingresses[i] = r.ID, r.IngressID
		targets[r.EntityType] = append(targets[r.EntityType], r.EntityID)
	}
	// All of them at once, so that the locks are taken in the order of the ids.
	if err := w.LockFrontends(ctx, tx, frontends); err != nil {
		return err
	}
	for _, typ := range []entity.Type{entity.DeploymentKind{}.Type(), entity.SessionKind{}.Type()} {
		ids := targets[string(typ)]
		if len(ids) == 0 {
			continue
		}
		if _, err := w.pendTargets(ctx, tx, typ, ids); err != nil {
			return err
		}
	}
	return w.syncGateways(ctx, tx, gatewaySync{ingresses: ingresses})
}
