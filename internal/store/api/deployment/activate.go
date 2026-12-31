package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// activated is the deployment after an activation and whether the request changed its target
// revision.
type activated struct {
	deployment deployment.Deployment
	changed    bool
}

// ActivateRevision makes a revision of the deployment its target revision: the worker deploys
// it. The gate is the UPDATE of the deployment. A deployment whose termination is requested is
// a conflict, and a revision of another deployment is not found. The target revision that is
// the revision already stays. The current revision of the primary group with no deployment
// under way (a target group, a state of deploying, or a target revision that is not the current
// one) is a conflict. After the commit of a change it wakes the worker.
func (s *Store) ActivateRevision(ctx context.Context, in deployment.ActivateInput) (deployment.Deployment, error) {
	a, err := pipeline.Write(ctx, s.std.Pipeline, activateWrite{s: s, in: in})
	if err != nil {
		return deployment.Deployment{}, err
	}
	if a.changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return a.deployment, nil
}

type activateWrite struct {
	s  *Store
	in deployment.ActivateInput
}

func (w activateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.ActivateRevisionOperation(), ID: w.in.DeploymentID.Runtime()}
}

func (w activateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (activated, error) {
	return w.s.activate(ctx, tx, w.in)
}

// activate makes the revision the target revision in the transaction.
func (s *Store) activate(ctx context.Context, tx pgx.Tx, in deployment.ActivateInput) (activated, error) {
	typ, op, q := deployment.Type(), errcode.Update, s.q
	cur, found, err := db.Optional(q.LockDeploymentForRevision(ctx, tx, in.DeploymentID))
	switch {
	case err != nil:
		return activated{}, db.TranslateError(err, typ, op)
	case !found:
		return activated{}, deployment.NotFound(op)
	}
	if err := deployment.CheckActivatable(op, deployment.DesiredState(cur.DesiredState)); err != nil {
		return activated{}, err
	}
	belongs, err := q.RevisionBelongsTo(ctx, tx, sqlgen.RevisionBelongsToParams{ID: in.RevisionID.UUID(), DeploymentID: in.DeploymentID})
	switch {
	case err != nil:
		return activated{}, db.TranslateError(err, typ, op)
	case !belongs:
		return activated{}, deployment.NotFoundMsg(op, "the revision does not belong to the deployment")
	}
	active, err := q.ActiveReplicaGroupOf(ctx, tx, in.DeploymentID)
	if err != nil {
		return activated{}, db.TranslateError(err, typ, op)
	}
	// A target revision other than the current one is a deployment under way too.
	underway := active.TargetRevisionID != active.CurrentRevisionID || active.TargetReplicaGroupID.Valid || deployment.State(active.State) == deployment.StateDeploying || deployment.State(active.State) == deployment.StateRollingBack
	if active.CurrentRevisionID.Valid && active.CurrentRevisionID.UUID == in.RevisionID.UUID() && !underway {
		return activated{}, deployment.Conflict(op, "the revision is already the current revision")
	}
	changed := !cur.TargetRevisionID.Valid || cur.TargetRevisionID.UUID != in.RevisionID.UUID()
	if changed {
		if err := s.checkActivation(ctx, tx, activationOf{
			deployment: in.DeploymentID,
			serving:    []uuid.NullUUID{cur.CurrentRevisionID},
			current:    active.CurrentRevisionID,
			revision:   in.RevisionID.UUID(), group: cur.ResourceGroupID,
		}); err != nil {
			return activated{}, err
		}
		if err := s.setTarget(ctx, tx, in.DeploymentID, in.RevisionID.UUID()); err != nil {
			return activated{}, err
		}
	}
	got, err := q.GetDeployment(ctx, tx, in.DeploymentID)
	if err != nil {
		return activated{}, db.TranslateError(err, typ, op)
	}
	shown, err := s.published(ctx, tx, op, toDeployment(got))
	if err != nil {
		return activated{}, err
	}
	return activated{deployment: shown, changed: changed}, nil
}

// activationOf is the revision an activation makes the target of a deployment, with the
// revisions that are served: a target that was never served keeps no port.
type activationOf struct {
	deployment entity.DeploymentID
	serving    []uuid.NullUUID
	revision   uuid.UUID
	// current is the revision the primary replica group serves.
	current uuid.NullUUID
	// group is the resource group of the deployment.
	group entity.ResourceGroupID
}

// checkActivation refuses a revision the ingresses of the deployment cannot take and one that
// asks a required slot as 0, unless it is the served one, and one that asks for a device model
// the resource group does not have.
func (s *Store) checkActivation(ctx context.Context, tx pgx.Tx, a activationOf) error {
	next, err := s.revisionPorts(ctx, tx, errcode.Update, uuid.NullUUID{UUID: a.revision, Valid: true})
	if err != nil {
		return err
	}
	if len(next) == 0 {
		return deployment.NotFound(errcode.Update)
	}
	// Going back to the revision that is served is not a new start.
	started := !a.current.Valid || a.current.UUID != a.revision
	if started {
		if err := s.checkActivationPorts(ctx, tx, a, next[0]); err != nil {
			return err
		}
	}
	rev, err := s.q.GetRevision(ctx, tx, a.revision)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if started {
		if err := s.checkRequiredSlots(ctx, tx, a.revision, rev.CudaDevices); err != nil {
			return err
		}
	}
	return s.checkDeviceModelOfGroup(ctx, tx, errcode.Update, sqlgen.DeviceModelOfResourceGroupParams{
		ResourceGroupID: a.group, DeviceModelID: rev.DeviceModelID})
}

// checkActivationPorts refuses the revision next whose ports the ingresses of the deployment
// cannot take (deployment.Activation).
func (s *Store) checkActivationPorts(ctx context.Context, tx pgx.Tx, a activationOf, next deployment.RevisionPorts) error {
	serving, err := s.revisionPorts(ctx, tx, errcode.Update, a.serving...)
	if err != nil {
		return err
	}
	backends, err := s.claim.Backends(ctx, tx, a.deployment.Runtime())
	if err != nil {
		return err
	}
	check := deployment.Activation{Serving: serving, Next: next, Backends: make([]deployment.ActivationBackend, len(backends))}
	for i, b := range backends {
		check.Backends[i] = deployment.ActivationBackend{Port: b.Port, Addressed: b.Addressed}
	}
	return check.Check(errcode.Update)
}

// checkRequiredSlots refuses a stored revision that asks a required slot as 0. devices are the
// whole GPU devices of the revision.
func (s *Store) checkRequiredSlots(ctx context.Context, tx pgx.Tx, revision uuid.UUID, devices int32) error {
	typ, op := deployment.Type(), errcode.Update
	rows, err := s.q.ListJudgedRevisionSlots(ctx, tx, revision)
	if err != nil {
		return db.TranslateError(err, typ, op)
	}
	var required []string
	slots := make([]resourceopts.Slot, len(rows))
	for i, r := range rows {
		slots[i] = resourceopts.Slot{SlotName: r.SlotName, Quantity: r.Quantity}
		if r.Required {
			required = append(required, r.SlotName)
		}
	}
	if why := resourceopts.RequiredSlotRefusal(required, slots, devices); why != "" {
		return errcode.NewEntity(typ, op, errcode.InvalidInput).WithMsg(why)
	}
	return nil
}

// checkDeviceModelOfGroup refuses the device model of a revision that is to be the target when
// no device of the resource group has it. A revision with none passes.
func (s *Store) checkDeviceModelOfGroup(ctx context.Context, tx pgx.Tx, op errcode.Operation, p sqlgen.DeviceModelOfResourceGroupParams) error {
	if p.DeviceModelID == nil {
		return nil
	}
	found, err := s.q.DeviceModelOfResourceGroup(ctx, tx, p)
	if err != nil {
		return db.TranslateError(err, deployment.Type(), op)
	}
	return deployment.CheckDeviceModelInResourceGroup(op, found)
}

// setTarget writes the target revision of a deployment whose termination is not requested.
func (s *Store) setTarget(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, revision uuid.UUID) error {
	n, err := s.q.SetTargetRevision(ctx, tx, sqlgen.SetTargetRevisionParams{ID: id, RevisionID: uuid.NullUUID{UUID: revision, Valid: true}})
	if err != nil {
		return db.TranslateError(err, deployment.Type(), errcode.Update)
	}
	if n == 0 {
		return deployment.Conflict(errcode.Update, "the termination of the deployment is requested")
	}
	return nil
}
