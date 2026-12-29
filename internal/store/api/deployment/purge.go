package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Purge deletes a terminated deployment at once, with the HARD_DELETE of the deployment, which
// the gate decides as the one of the model deployment for an owned one. A deployment that is not
// terminated and one of a deployment group that is not terminated are a conflict.
func (s *Store) Purge(ctx context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	return standard.PurgeNow(ctx, s.std, deploymentRows{s: s}, id)
}

// Lock holds the deployment row and reads it. A model deployment that is not migrated is
// migrated first, so that it is purged as a model deployment (BEP-1104).
func (r deploymentRows) Lock(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, op errcode.Operation) (deployment.Deployment, error) {
	if _, err := r.s.migrateModel(ctx, tx, id); err != nil {
		return deployment.Deployment{}, err
	}
	got, err := r.s.q.LockDeployment(ctx, tx, id)
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, deployment.Type(), op)
	}
	return toDeployment(sqlgen.GetDeploymentRow(got)), nil
}

func (r deploymentRows) PurgeRow(id entity.DeploymentID) row.Purger {
	return deploymentPurger{s: r.s, id: id}
}

// deploymentPurger is the delete of a deployment through the deployment API.
type deploymentPurger struct {
	s  *Store
	id entity.DeploymentID
}

func (p deploymentPurger) Conflicts() []row.Conflict {
	return []row.Conflict{
		notTerminated{s: p.s, id: p.id, check: deployment.CheckPurgeable},
		inDeploymentGroup{s: p.s, id: p.id, op: errcode.Purge},
	}
}

func (p deploymentPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	return p.s.deleteDeployment(ctx, tx, p.id, deployment.Type())
}

func (p deploymentPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (deploymentPurger) Guards() []row.Guard { return nil }

// deleteDeployment deletes a deployment, which takes its model deployment with it, the session
// groups of its replica groups and the graph nodes of all three. typ is the entity the errors
// name.
func (s *Store) deleteDeployment(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, typ entity.Type) (bool, error) {
	op := errcode.Purge
	groups, err := s.q.ListReplicaGroupSessionGroups(ctx, tx, id)
	if err != nil {
		return false, db.TranslateError(err, typ, op)
	}
	n, err := s.q.DeleteDeployment(ctx, tx, id)
	if err != nil || n == 0 {
		return false, db.TranslateError(err, typ, op)
	}
	ids := make([]uuid.UUID, len(groups))
	// A deployment with no owner has no node of a model deployment, which the teardown passes over.
	nodes := []entity.RuntimeID{id.Runtime(), entity.NewID[modeldeployment.Kind](id.UUID()).Runtime()}
	for i, g := range groups {
		ids[i] = g.UUID()
		nodes = append(nodes, g.Runtime())
	}
	if err := s.q.DeleteSessionGroups(ctx, tx, ids); err != nil {
		return false, db.TranslateError(err, typ, op)
	}
	return true, s.std.Graph.TeardownAll(ctx, tx, nodes)
}

// notTerminated is the conflict of the purge of a deployment that is not terminated. check is
// the rule of the entity the request names.
type notTerminated struct {
	s     *Store
	id    entity.DeploymentID
	check func(deployment.State) error
}

func (c notTerminated) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	got, err := c.s.q.GetDeployment(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), errcode.Purge)
	}
	return c.check(deployment.State(got.State)) != nil, nil
}

func (c notTerminated) Err() error { return c.check(deployment.StateTerminating) }
