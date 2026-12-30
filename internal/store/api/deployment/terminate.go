package deploymentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

// terminated is the deployment after a termination request and whether the request changed
// it.
type terminated struct {
	deployment deployment.Deployment
	changed    bool
}

// Terminate requests the termination of a deployment: desired_state becomes terminated, and
// force records the time of a forced request. The reconciler does the termination. The same
// transaction releases its ingress frontends (ingressclaim.Writer.ReleaseTarget). A deployment
// whose termination is requested stays as it is, but for an address it still holds. After the commit of a request that changed
// the row it wakes the reconciler of the deployment.
func (s *Store) Terminate(ctx context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.Deployment, error) {
	t, err := pipeline.Write(ctx, s.std.Pipeline, terminateWrite{s: s, id: id, force: in.Force})
	if err != nil {
		return deployment.Deployment{}, err
	}
	if t.changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return t.deployment, nil
}

// PartialBulkTerminate requests the termination of each deployment of ids. An item that
// fails is in Failed and does not undo the others. After the commit the reconciler is woken
// once when an item changed.
func (s *Store) PartialBulkTerminate(ctx context.Context, in deployment.BulkTerminateInput) (query.Partial[entity.DeploymentID, deployment.Deployment], error) {
	op := deployment.PartialBulkTerminateOperation(in.Force)
	if err := deployment.ValidateBulkIDs(op.CodeOperation, in.IDs); err != nil {
		return query.Partial[entity.DeploymentID, deployment.Deployment]{}, err
	}
	res, err := pipeline.WriteBulk(ctx, s.std.Pipeline, bulkTerminateWrite{s: s, ids: in.IDs, force: in.Force})
	if err != nil {
		return query.Partial[entity.DeploymentID, deployment.Deployment]{}, err
	}
	out := query.Partial[entity.DeploymentID, deployment.Deployment]{Failed: res.Failed}
	changed := false
	for _, t := range res.Successes {
		out.Successes = append(out.Successes, t.deployment)
		changed = changed || t.changed
	}
	if changed {
		s.std.Wakeup.Notify(deployment.Type())
	}
	return out, nil
}

type terminateWrite struct {
	s     *Store
	id    entity.DeploymentID
	force bool
}

func (w terminateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.TerminateOperation(w.force), ID: w.id.Runtime()}
}

func (w terminateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (terminated, error) {
	return w.s.terminate(ctx, tx, w.id, w.force)
}

type bulkTerminateWrite struct {
	s     *Store
	ids   []entity.DeploymentID
	force bool
}

func (w bulkTerminateWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: deployment.PartialBulkTerminateOperation(w.force), Kind: rbac.BulkEntities}
}

func (w bulkTerminateWrite) Items() []entity.DeploymentID { return w.ids }

func (bulkTerminateWrite) Targets(id entity.DeploymentID) []entity.RuntimeID {
	return []entity.RuntimeID{id.Runtime()}
}

func (w bulkTerminateWrite) Write(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (terminated, error) {
	return w.s.terminate(ctx, tx, id, w.force)
}

// terminate writes the request in the transaction. A deployment whose termination is already
// requested is read and returned unchanged, and a deployment that does not exist is NotFound.
func (s *Store) terminate(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, force bool) (terminated, error) {
	op := deployment.TerminateOperation(force).CodeOperation
	if err := s.checkNotInDeploymentGroup(ctx, tx, id, op); err != nil {
		return terminated{}, err
	}
	_, found, err := db.Optional(s.q.TerminateDeployment(ctx, tx, sqlgen.TerminateDeploymentParams{ID: id, Force: force}))
	if err != nil {
		return terminated{}, db.TranslateError(err, deployment.Type(), op)
	}
	if found {
		// Temporary exception: move to standard when it has a termination request function.
		err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
			Target: id.Runtime(),
			From:   lifecycle.DesiredState(deployment.DesiredReady),
			To:     lifecycle.DesiredState(deployment.DesiredTerminated),
		})
		if err != nil {
			return terminated{}, err
		}
	} else if _, err := s.q.LockDeployment(ctx, tx, id); err != nil {
		return terminated{}, db.TranslateError(err, deployment.Type(), op)
	}
	// A request made again releases too: a deployment may hold addresses from before.
	released, err := s.claim.ReleaseTarget(ctx, tx, id.Runtime())
	if err != nil {
		return terminated{}, err
	}
	if err := ingressclaim.RecordRelease(ctx, tx, s.history, released); err != nil {
		return terminated{}, err
	}
	got, err := s.q.GetDeployment(ctx, tx, id)
	if err != nil {
		return terminated{}, db.TranslateError(err, deployment.Type(), op)
	}
	shown, err := s.published(ctx, tx, op, toDeployment(got))
	if err != nil {
		return terminated{}, err
	}
	return terminated{deployment: shown, changed: found}, nil
}
