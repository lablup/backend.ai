package ingressfrontendstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// PurgeIngress deletes an ingress of a session or a deployment with its HARD_DELETE. Its
// frontends become releasing and the worker removes it with the last one; one with no frontend is
// deleted at once, with its tokens and shares. A request for one that is being deleted succeeds.
// A token of it that a dependency of a deployment group refers to is a conflict. It returns the
// ingress as it is left, or with no frontend as it was.
//
// A delete at once of an ingress of a deployment leaves its other frontends pending and wakes the
// deployment worker after the commit.
func (s *Store) PurgeIngress(ctx context.Context, id ingress.IngressID) (ingressfrontend.Ingress, error) {
	var pended bool
	v, err := pipeline.Write(ctx, s.env, ingressPurge{s: s, id: id, pended: &pended})
	if err == nil && pended {
		s.wakeup.Notify(deployment.Type())
	}
	return v, err
}

type ingressPurge struct {
	s  *Store
	id ingress.IngressID
	// pended is set to true when the delete leaves frontends of the deployment to be written.
	pended *bool
}

func (w ingressPurge) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: ingressfrontend.PurgeIngressOperation(), ID: w.id.Runtime()}
}

// Write locks the session or the deployment and then the ingress.
func (w ingressPurge) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.Ingress, error) {
	*w.pended = false
	var none ingressfrontend.Ingress
	typ, op := ingress.Kind{}.Type(), errcode.Purge
	rows := ingressRows{s: w.s}
	// The target of an ingress does not change.
	before, err := rows.Read(ctx, tx, w.id, op)
	if err != nil {
		return none, err
	}
	if err := w.lockTarget(ctx, tx, before.Target); err != nil {
		return none, err
	}
	if _, err := w.s.q.LockPurgedIngress(ctx, tx, w.id.UUID()); err != nil {
		return none, db.TranslateError(err, typ, op)
	}
	referred, err := w.s.q.IngressTokenReferred(ctx, tx, w.id.UUID())
	switch {
	case err != nil:
		return none, db.TranslateError(err, typ, op)
	case referred:
		return none, errcode.NewEntity(typ, op, errcode.Conflict).WithMsg("a dependency of a deployment group uses a token of the ingress")
	}
	released, err := w.s.claim.ReleaseIngress(ctx, tx, before.Target, w.id.UUID())
	if err != nil {
		return none, err
	}
	if err := ingressclaim.RecordRelease(ctx, tx, w.s.history, released); err != nil {
		return none, err
	}
	if len(released.Removed) > 0 {
		*w.pended = before.Target.Type == (entity.DeploymentKind{}).Type()
		before.Frontends = []ingressfrontend.FrontendInfo{}
		return before, nil
	}
	return rows.Read(ctx, tx, w.id, op)
}

// lockTarget takes the row lock that orders the delete with the writes of the addresses and the
// tokens of the target and with the worker that removes a released frontend.
func (w ingressPurge) lockTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) error {
	var err error
	if target.Type == (entity.SessionKind{}).Type() {
		_, err = w.s.q.LockSessionOfIngress(ctx, tx, target.UUID)
	} else {
		_, err = w.s.q.LockDeploymentOfFrontend(ctx, tx, entity.NewID[entity.DeploymentKind](target.UUID))
	}
	return db.TranslateError(err, target.Type, errcode.Purge)
}
