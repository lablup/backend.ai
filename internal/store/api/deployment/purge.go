package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Purge deletes a terminated deployment at once, with the HARD_DELETE of the deployment, an
// owned one included. A deployment that is not
// terminated, one of a deployment group that is not terminated and one with an ingress, whose
// address the worker has yet to close, are a conflict.
func (s *Store) Purge(ctx context.Context, id entity.DeploymentID) (deployment.Deployment, error) {
	return standard.PurgeNow(ctx, s.std, deploymentRows{s: s}, id)
}

// Lock holds the deployment row and reads it.
func (r deploymentRows) Lock(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, op errcode.Operation) (deployment.Deployment, error) {
	got, err := r.s.q.LockDeployment(ctx, tx, id)
	if err != nil {
		return deployment.Deployment{}, db.TranslateError(err, deployment.Type(), op)
	}
	return r.s.published(ctx, tx, op, toDeployment(sqlgen.GetDeploymentRow(got)))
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
		hasUnreleasedIngresses(p),
		hasIngresses(p),
		hasEnvironmentGroups(p),
		hasUnrecordedUsage(p),
	}
}

func (p deploymentPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	return p.s.deleteDeployment(ctx, tx, p.id, deployment.Type())
}

func (p deploymentPurger) Target() entity.RuntimeID { return p.id.Runtime() }

func (deploymentPurger) Guards() []row.Guard { return nil }

// deleteDeployment deletes a deployment, which takes its model deployment with it, the session
// groups of its replica groups and the graph nodes of the deployment and the session groups. typ is the entity the errors
// name.
func (s *Store) deleteDeployment(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, typ entity.Type) (bool, error) {
	op := errcode.Purge
	groups, err := s.q.ListReplicaGroupSessionGroups(ctx, tx, id)
	if err != nil {
		return false, db.TranslateError(err, typ, op)
	}
	if err := s.q.LockPurgedGroups(ctx, tx, id.UUID()); err != nil {
		return false, db.TranslateError(err, typ, op)
	}
	if err := s.q.KeepGroupServices(ctx, tx, id.UUID()); err != nil {
		return false, db.TranslateError(err, typ, op)
	}
	n, err := s.q.DeleteDeployment(ctx, tx, id)
	if err != nil || n == 0 {
		return false, db.TranslateError(err, typ, op)
	}
	ids := make([]uuid.UUID, 0, len(groups))
	nodes := []entity.RuntimeID{id.Runtime()}
	for _, g := range groups {
		if g == nil {
			continue
		}
		ids = append(ids, g.UUID())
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

// hasUnreleasedIngresses is the conflict of the purge of a deployment with an ingress no release
// was asked for, as one that ended before a termination released them: waiting does not end it.
type hasUnreleasedIngresses struct {
	s  *Store
	id entity.DeploymentID
}

func (c hasUnreleasedIngresses) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	return c.s.hasIngress(ctx, tx, sqlgen.DeploymentHasIngressesParams{ID: c.id.UUID(), Unrequested: true})
}

func (hasUnreleasedIngresses) Err() error {
	return deployment.Conflict(errcode.Purge,
		"the deployment still has ingresses that are not being removed; request its termination again")
}

// hasIngresses is the conflict of the purge of a deployment whose ingresses are left: the worker
// deletes them once it has closed their addresses.
type hasIngresses struct {
	s  *Store
	id entity.DeploymentID
}

func (c hasIngresses) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	return c.s.hasIngress(ctx, tx, sqlgen.DeploymentHasIngressesParams{ID: c.id.UUID()})
}

func (hasIngresses) Err() error {
	return deployment.Conflict(errcode.Purge,
		"the addresses of the deployment are not closed yet; purge it after the worker has removed its ingresses")
}

// hasEnvironmentGroups is the conflict of the purge of a deployment whose replica groups an
// execution environment may still hold: the worker deletes them once the deployment ended.
type hasEnvironmentGroups struct {
	s  *Store
	id entity.DeploymentID
}

func (c hasEnvironmentGroups) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	found, err := c.s.q.DeploymentHasEnvironmentGroups(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), errcode.Purge)
	}
	return found, nil
}

func (hasEnvironmentGroups) Err() error {
	return deployment.Conflict(errcode.Purge,
		"the replica groups of the deployment are not deleted from the execution environment yet; purge it later")
}

// hasUnrecordedUsage is the conflict of the purge of a deployment with an ended replica whose
// usage is not recorded yet: the delete takes the replica with it.
type hasUnrecordedUsage struct {
	s  *Store
	id entity.DeploymentID
}

func (c hasUnrecordedUsage) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	found, err := c.s.q.DeploymentHasUnrecordedReplicaUsage(ctx, tx, c.id.UUID())
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), errcode.Purge)
	}
	return found, nil
}

func (hasUnrecordedUsage) Err() error {
	return deployment.Conflict(errcode.Purge,
		"the usage of the replicas of the deployment is not recorded yet; purge it later")
}

func (s *Store) hasIngress(ctx context.Context, tx pgx.Tx, p sqlgen.DeploymentHasIngressesParams) (bool, error) {
	found, err := s.q.DeploymentHasIngresses(ctx, tx, p)
	if err != nil {
		return false, db.TranslateError(err, deployment.Type(), errcode.Purge)
	}
	return found, nil
}
