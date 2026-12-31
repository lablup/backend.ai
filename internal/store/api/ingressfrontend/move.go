package ingressfrontendstore

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// MoveFrontend moves a frontend of a session or a deployment to another ingress gateway group
// with the UPDATE of its ingress, and makes it pending with the id and the URL it has. The tokens
// are of the ingress and stay. The previous address is held until the worker closes it
// (ingressclaim.Writer.Regroup). A name that breaks the rules, a port outside the pool, a group
// the domain and the project of the target do not both allow and a session that is a replica are
// invalid input. So is a port of the ingress of a deployment that the active revisions do not
// have; a revision whose ports are pending is not checked for the port. A session that has ended
// or is being terminated, a terminating deployment, an ingress whose deletion is wanted, a
// releasing frontend, the group the frontend is in, a name or a strict port in use and a group
// that has a frontend of the app or port are a conflict.
func (s *Store) MoveFrontend(ctx context.Context, in ingressfrontend.MoveInput) (ingressfrontend.FrontendInfo, error) {
	return s.pend(pipeline.Write(ctx, s.env, moveWrite{s: s, in: in}))
}

type moveWrite struct {
	s  *Store
	in ingressfrontend.MoveInput
}

func (moveWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.MoveOperation(), Read: ingressfrontend.GetIngressOperation()}
}

func (w moveWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ingressOfFrontend(ctx, tx, w.in.ID, errcode.Update)
}

func (w moveWrite) AuditDetail() string {
	return "ingress frontend " + w.in.ID.String() + " to ingress gateway group " + w.in.GroupID.String()
}

func (w moveWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	var none ingressfrontend.FrontendInfo
	// The lock of the target orders the moves of its frontends, so the group read below holds.
	locked, err := w.s.lockTargetOfFrontend(ctx, tx, w.in.ID, errcode.Update)
	if err != nil {
		return none, err
	}
	if err := locked.checkAddressable(errcode.Update); err != nil {
		return none, err
	}
	cur, err := w.s.written(ctx, tx, locked, w.in.ID)
	if err != nil {
		return none, err
	}
	if err := w.lockIngress(ctx, tx, cur.IngressID); err != nil {
		return none, err
	}
	if cur.Group.ID == w.in.GroupID {
		return none, errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), errcode.Update, errcode.Conflict).
			WithMsg("the ingress frontend is in the ingress gateway group already")
	}
	// The ports of the revisions are of deployments.
	if !locked.isSession() {
		if err := w.checkPort(ctx, tx, locked, cur.TargetPort); err != nil {
			return none, err
		}
	}
	// The frontends of the apps of sessions and of deployments are HTTP.
	err = w.s.claim.Regroup(ctx, tx, ingressclaim.Regroup{
		Target: locked.target, Frontend: w.in.ID.UUID(), Group: w.in.GroupID.Runtime(), Protocol: ingressclaim.ProtocolHTTP,
		Subdomain: w.in.Subdomain, Port: w.in.Port, Enforcement: ingressclaim.PortEnforcement(w.in.Enforcement),
		GroupPath: "ingress_gateway_group_id",
	})
	if err != nil {
		return none, err
	}
	return w.s.written(ctx, tx, locked, w.in.ID)
}

// checkPort checks the port of the frontend of a deployment in the new group.
func (w moveWrite) checkPort(ctx context.Context, tx pgx.Tx, locked lockedTarget, port *int) error {
	serving, err := w.s.revisionPorts(ctx, tx, locked.revisions)
	if err != nil {
		return err
	}
	// The address exists already, so a revision whose ports are not filled yet does not refuse
	// its move.
	serving = slices.DeleteFunc(serving, deployment.RevisionPorts.PortPending)
	others, err := otherPortForms(errcode.Update, port, serving)
	if err != nil {
		return err
	}
	return w.s.checkOtherForm(ctx, tx, otherForm{op: errcode.Update, deployment: locked.target.UUID,
		forms: others, group: w.in.GroupID})
}

// lockIngress locks the ingress and refuses one whose deletion is wanted.
func (w moveWrite) lockIngress(ctx context.Context, tx pgx.Tx, id ingress.IngressID) error {
	typ := ingress.Kind{}.Type()
	purged, err := w.s.q.LockIngressOfFrontend(ctx, tx, id.UUID())
	switch {
	case err != nil:
		return db.TranslateError(err, typ, errcode.Update)
	case purged:
		return errcode.NewEntity(typ, errcode.Update, errcode.Conflict).WithMsg("the ingress is being deleted")
	}
	return nil
}
