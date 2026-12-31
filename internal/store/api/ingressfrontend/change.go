package ingressfrontendstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// UpdateFrontend changes the name and port of a frontend of a session or a deployment with the
// UPDATE of its ingress, and makes it pending with the id, the tokens and the URL it has. A name
// that breaks the rules, a port outside the pool, a group no longer allowed and a session that is
// a replica are invalid input. A session that has ended or is being terminated, a terminating
// deployment, a releasing frontend and a name or a strict port in use are a conflict. An update
// that changes neither the name nor the port writes nothing and wakes no worker.
func (s *Store) UpdateFrontend(ctx context.Context, in ingressfrontend.UpdateInput) (ingressfrontend.FrontendInfo, error) {
	var woke bool
	v, err := pipeline.Write(ctx, s.env, updateWrite{s: s, in: in, woke: &woke})
	if !woke {
		return v, err
	}
	return s.pend(v, err)
}

// PurgeFrontend makes a frontend of a session or a deployment releasing with the UPDATE of its
// ingress. The worker removes the address and the row. A releasing one is a conflict.
func (s *Store) PurgeFrontend(ctx context.Context, id ingressfrontendid.FrontendID) (ingressfrontend.FrontendInfo, error) {
	return pipeline.Write(ctx, s.env, purgeWrite{s: s, id: id})
}

type updateWrite struct {
	s  *Store
	in ingressfrontend.UpdateInput
	// woke is set to true when the update changes the frontend.
	woke *bool
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.UpdateOperation(), Read: ingressfrontend.GetIngressOperation()}
}

func (w updateWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ingressOfFrontend(ctx, tx, w.in.ID, errcode.Update)
}

func (w updateWrite) AuditDetail() string { return "ingress frontend " + w.in.ID.String() }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	locked, err := w.s.lockTargetOfFrontend(ctx, tx, w.in.ID, errcode.Update)
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	if err := locked.checkAddressable(errcode.Update); err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	// The frontends of the apps of sessions and of deployments are HTTP.
	changed, err := w.s.claim.Readdress(ctx, tx, ingressclaim.Readdress{
		Target: locked.target, Frontend: w.in.ID.UUID(), Protocol: ingressclaim.ProtocolHTTP,
		Subdomain: w.in.Subdomain, Port: w.in.Port, Enforcement: ingressclaim.PortEnforcement(w.in.Enforcement),
	})
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	*w.woke = changed
	return w.s.written(ctx, tx, locked, w.in.ID)
}

type purgeWrite struct {
	s  *Store
	id ingressfrontendid.FrontendID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: ingressfrontend.PurgeOperation(), Read: ingressfrontend.GetIngressOperation()}
}

func (w purgeWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ingressOfFrontend(ctx, tx, w.id, errcode.Purge)
}

func (w purgeWrite) AuditDetail() string { return "ingress frontend " + w.id.String() }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressfrontend.FrontendInfo, error) {
	locked, err := w.s.lockTargetOfFrontend(ctx, tx, w.id, errcode.Purge)
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	if err := w.s.claim.ReleaseFrontend(ctx, tx, locked.target, w.id.UUID()); err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	return w.s.written(ctx, tx, locked, w.id)
}

// ingressOfFrontend is the ingress of a frontend, which decides a write of it.
func (s *Store) ingressOfFrontend(ctx context.Context, tx pgx.Tx, id ingressfrontendid.FrontendID, op errcode.Operation) ([]entity.RuntimeID, error) {
	row, err := s.q.GetIngressFrontendTarget(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontendid.Kind{}.FieldType(), op)
	}
	return []entity.RuntimeID{row.IngressID.Runtime()}, nil
}

// ownerOfFrontend is the session or the deployment of the backend of a frontend.
func (s *Store) ownerOfFrontend(ctx context.Context, tx pgx.Tx, id ingressfrontendid.FrontendID, op errcode.Operation) ([]entity.RuntimeID, error) {
	row, err := s.q.GetIngressFrontendTarget(ctx, tx, id)
	if err != nil {
		return nil, db.TranslateError(err, ingressfrontendid.Kind{}.FieldType(), op)
	}
	return []entity.RuntimeID{{Type: entity.Type(row.EntityType), UUID: row.EntityID}}, nil
}

// lockedTarget is the session or the deployment of a frontend under its row lock.
type lockedTarget struct {
	target entity.RuntimeID
	// op is the operation of the write.
	op errcode.Operation
	// session is the state of a session.
	session session.Session
	// desired and revisions, the current and the target one, are of a deployment.
	desired   deployment.DesiredState
	revisions []uuid.NullUUID
}

func (t lockedTarget) isSession() bool { return t.target.Type == session.Type() }

// checkAddressable checks that the target can get or change an address.
func (t lockedTarget) checkAddressable(op errcode.Operation) error {
	if t.isSession() {
		return session.CheckAddressable(op, t.session)
	}
	return deployment.CheckUpdatable(t.desired)
}

// lockTarget locks the target, which every write of its frontends holds.
func (s *Store) lockTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID, op errcode.Operation) (lockedTarget, error) {
	out := lockedTarget{target: target, op: op}
	if out.isSession() {
		cur, err := s.q.LockSessionOfFrontend(ctx, tx, target.UUID)
		if err != nil {
			return out, db.TranslateError(err, target.Type, op)
		}
		out.session = session.Session{State: session.State(cur.State), DesiredState: session.DesiredState(cur.DesiredState)}
		if cur.ReplicaID.Valid {
			out.session.ReplicaID = &cur.ReplicaID.UUID
		}
		return out, nil
	}
	cur, err := s.q.LockDeploymentOfFrontend(ctx, tx, entity.NewID[entity.DeploymentKind](target.UUID))
	if err != nil {
		return out, db.TranslateError(err, target.Type, op)
	}
	out.desired = deployment.DesiredState(cur.DesiredState)
	out.revisions = []uuid.NullUUID{cur.CurrentRevisionID, cur.TargetRevisionID}
	return out, nil
}

// lockTargetOfFrontend is lockTarget of the target of a frontend.
func (s *Store) lockTargetOfFrontend(ctx context.Context, tx pgx.Tx, id ingressfrontendid.FrontendID, op errcode.Operation) (lockedTarget, error) {
	owners, err := s.ownerOfFrontend(ctx, tx, id, op)
	if err != nil {
		return lockedTarget{}, err
	}
	return s.lockTarget(ctx, tx, owners[0], op)
}

// written reads a frontend of the locked target the transaction wrote.
func (s *Store) written(ctx context.Context, tx pgx.Tx, locked lockedTarget, id ingressfrontendid.FrontendID) (ingressfrontend.FrontendInfo, error) {
	items, err := s.byID(ctx, tx, locked.target.Type, []ingressfrontendid.FrontendID{id})
	if err != nil {
		return ingressfrontend.FrontendInfo{}, err
	}
	if len(items) == 0 {
		return ingressfrontend.FrontendInfo{}, errcode.NewEntity(ingressfrontendid.Kind{}.FieldType(), locked.op, errcode.Internal).WithMsg("the written row is not read")
	}
	return items[0], nil
}
