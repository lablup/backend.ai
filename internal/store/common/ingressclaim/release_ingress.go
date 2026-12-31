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
//
// An ingress deleted here takes a backend from the target, so its other frontends, the releasing
// ones left as they are, are made pending. Released.Pended then tells the caller to wake the
// Machine of the target after the commit.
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
	if err != nil {
		return none, err
	}
	deployment := target.Type == (entity.DeploymentKind{}).Type()
	if len(released.Removed) > 0 {
		if released.Pended, err = w.pendRemaining(ctx, tx, target); err != nil {
			return none, err
		}
	}
	if !deployment {
		return released, nil
	}
	// The release may be of the last frontend of a deployment that waited.
	return released, w.RecordTrafficApplied(ctx, tx, target.UUID)
}

// pendRemaining makes the frontends left to the target pending and reports whether its Machine
// has a write to do. A deployment has one even with no frontend left.
func (w *Writer) pendRemaining(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) (bool, error) {
	if target.Type == (entity.DeploymentKind{}).Type() {
		return true, w.Pend(ctx, tx, []uuid.UUID{target.UUID})
	}
	left, err := w.Frontends(ctx, tx, target)
	if err != nil || len(left) == 0 {
		return false, err
	}
	return true, w.PendSessions(ctx, tx, []entity.SessionID{entity.NewID[entity.SessionKind](target.UUID)})
}
