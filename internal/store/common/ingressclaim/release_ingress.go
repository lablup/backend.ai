package ingressclaim

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ReleaseIngress is ReleaseTarget for one ingress of the target: its frontends become releasing
// and it is wanted purged, and one with no frontend goes now. The caller holds the row locks of
// the target and the ingress and records what is returned. One wanted purged already stays so.
func (w *Writer) ReleaseIngress(ctx context.Context, tx pgx.Tx, target entity.RuntimeID, ingress uuid.UUID) (Released, error) {
	var none Released
	claim := Input{Target: target, op: errcode.Purge}
	groups, err := w.q.ListClaimIngressGroups(ctx, tx, ingress)
	if err != nil {
		return none, translate(err, claim)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return none, translate(err, claim)
	}
	if err := w.q.ReleaseClaimIngressFrontends(ctx, tx, ingress); err != nil {
		return none, translate(err, claim)
	}
	released, err := w.wantPurged(ctx, tx, claim, []uuid.UUID{ingress})
	if err != nil || target.Type != (entity.DeploymentKind{}).Type() {
		return released, err
	}
	// The release may be of the last frontend of a deployment that waited.
	return released, w.RecordTrafficApplied(ctx, tx, target.UUID)
}
