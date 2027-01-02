package workerproject

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/project/internal/sqlgen"
)

const deleteDeploymentsPhase = "delete_deployments"

// DeleteDeploymentsCandidates returns at most limit purging projects that have something
// DeleteDeployments would change and whose last failure row of the phase delete_deployments,
// after the last state change, is not within the backoff of base, at most maximum.
func (s *Store) DeleteDeploymentsCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.DeleteDeploymentsCandidates(ctx, s.deps.Pool, sqlgen.DeleteDeploymentsCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the projects to delete the deployments of: %w", err)
	}
	return ids, nil
}

// DeleteDeployments deletes the ended deployments and then the ended deployment groups of each
// purging project of ids, Options.DeleteBatch a transaction until none is left, asks to release
// the addresses of the ended deployments no release was asked for and returns the projects
// where anything changed. A deployment released here is deleted by a later call. A project that
// succeeds after a failure gets the completion row of the phase. A call that fails after a
// commit wakes the project Machine, since the error drops the results.
func (s *Store) DeleteDeployments(ctx context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	var changed []entity.ProjectID
	committed := 0
	for _, id := range ids {
		n, err := s.deleteEndedChildren(ctx, id)
		committed += n
		if err == nil {
			err = s.completePhase(ctx, id, deleteDeploymentsPhase)
		}
		if err != nil {
			if committed > 0 {
				s.deps.Wake.Notify(entity.ProjectKind{}.Type())
			}
			return nil, err
		}
		if n > 0 {
			changed = append(changed, id)
		}
	}
	return changed, nil
}

// deleteEndedChildren runs one project and returns how many rows it committed a change of,
// with an error too.
func (s *Store) deleteEndedChildren(ctx context.Context, id entity.ProjectID) (int, error) {
	deployments, err := s.deleteEndedDeployments(ctx, id)
	if err != nil {
		return deployments, err
	}
	groups, err := s.deleteEndedGroups(ctx, id)
	if err != nil {
		return deployments + groups, err
	}
	released, err := s.releaseDeployments(ctx, id)
	return deployments + groups + released, err
}

// deleteEndedDeployments deletes batches until one deletes nothing or ctx ends.
func (s *Store) deleteEndedDeployments(ctx context.Context, id entity.ProjectID) (int, error) {
	total := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := s.deleteDeploymentBatch(ctx, id)
		if err != nil || n == 0 {
			return total, err
		}
		total += n
	}
}

// deleteEndedGroups is deleteEndedDeployments for the deployment groups.
func (s *Store) deleteEndedGroups(ctx context.Context, id entity.ProjectID) (int, error) {
	total := 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := s.deleteGroupBatch(ctx, id)
		if err != nil || n == 0 {
			return total, err
		}
		total += n
	}
}

// deleteDeploymentBatch deletes one batch of ended deployments in one transaction.
func (s *Store) deleteDeploymentBatch(ctx context.Context, project entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		var err error
		n, err = s.deleteEnded(ctx, tx, project)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("delete the ended deployments of the project %s: %w", project, err)
	}
	return n, nil
}

// deleteEnded locks the deployments of one batch, then their replica groups, reads the
// condition again and deletes them with the records of their app Services, their session
// groups and the graph nodes.
func (s *Store) deleteEnded(ctx context.Context, tx pgx.Tx, project entity.ProjectID) (int, error) {
	locked, err := s.q.LockEndedDeployments(ctx, tx, sqlgen.LockEndedDeploymentsParams{ProjectID: project, Lim: lim(s.opts.DeleteBatch)})
	if err != nil || len(locked) == 0 {
		return 0, err
	}
	if err := s.q.LockEndedReplicaGroups(ctx, tx, sqlgen.LockEndedReplicaGroupsParams{Ids: childUUIDs(locked), ProjectID: project}); err != nil {
		return 0, err
	}
	ended, err := s.q.RecheckEndedDeployments(ctx, tx, sqlgen.RecheckEndedDeploymentsParams{Ids: childUUIDs(locked), ProjectID: project})
	if err != nil || len(ended) == 0 {
		return 0, err
	}
	ids := childUUIDs(ended)
	sessionGroups, err := s.q.EndedSessionGroups(ctx, tx, sqlgen.EndedSessionGroupsParams{Ids: ids, ProjectID: project})
	if err != nil {
		return 0, err
	}
	if err := s.q.DeleteEndedServiceRecords(ctx, tx, sqlgen.DeleteEndedServiceRecordsParams{Ids: ids, ProjectID: project}); err != nil {
		return 0, err
	}
	n, err := s.q.DeleteEndedDeployments(ctx, tx, sqlgen.DeleteEndedDeploymentsParams{Ids: ids, ProjectID: project})
	if err != nil || n == 0 {
		return 0, err
	}
	groupIDs := make([]uuid.UUID, 0, len(sessionGroups))
	for _, g := range sessionGroups {
		if g != nil {
			groupIDs = append(groupIDs, g.UUID())
		}
	}
	deleted, err := s.q.DeleteEndedSessionGroups(ctx, tx, sqlgen.DeleteEndedSessionGroupsParams{Ids: groupIDs, ProjectID: project})
	if err != nil {
		return 0, err
	}
	nodes := make([]entity.RuntimeID, 0, len(ended)+len(deleted))
	for _, id := range ended {
		nodes = append(nodes, id.Runtime())
	}
	for _, id := range deleted {
		nodes = append(nodes, id.Runtime())
	}
	return int(n), s.graph.TeardownAll(ctx, tx, nodes)
}

// deleteGroupBatch deletes one batch of ended deployment groups in one transaction: the tokens
// of the dependencies first, then the rows and their graph nodes.
func (s *Store) deleteGroupBatch(ctx context.Context, project entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockEndedDeploymentGroups(ctx, tx, sqlgen.LockEndedDeploymentGroupsParams{ProjectID: project, Lim: lim(s.opts.DeleteBatch)})
		if err != nil || len(locked) == 0 {
			return err
		}
		ids := childUUIDs(locked)
		if err := s.q.DeleteEndedDeploymentGroupTokens(ctx, tx, sqlgen.DeleteEndedDeploymentGroupTokensParams{Ids: ids, ProjectID: project}); err != nil {
			return err
		}
		deleted, err := s.q.DeleteEndedDeploymentGroups(ctx, tx, sqlgen.DeleteEndedDeploymentGroupsParams{Ids: ids, ProjectID: project})
		if err != nil {
			return err
		}
		nodes := make([]entity.RuntimeID, 0, len(deleted))
		for _, id := range deleted {
			nodes = append(nodes, id.Runtime())
		}
		n = len(deleted)
		return s.graph.TeardownAll(ctx, tx, nodes)
	})
	if err != nil {
		return 0, fmt.Errorf("delete the ended deployment groups of the project %s: %w", project, err)
	}
	return n, nil
}

// releaseDeployments asks to release the addresses of the ended deployments no release was
// asked for and returns how many. Each deployment is a transaction, as in requestDeployments.
func (s *Store) releaseDeployments(ctx context.Context, project entity.ProjectID) (int, error) {
	list, err := s.q.UnreleasedDeployments(ctx, s.deps.Pool, project)
	if err != nil {
		return 0, fmt.Errorf("read the unreleased deployments of the project %s: %w", project, err)
	}
	n := 0
	for _, id := range list {
		ok, err := s.releaseDeployment(ctx, project, id)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

func (s *Store) releaseDeployment(ctx context.Context, project entity.ProjectID, id entity.DeploymentID) (bool, error) {
	ok := false
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockUnreleasedDeployment(ctx, tx, sqlgen.LockUnreleasedDeploymentParams{ID: id, ProjectID: project})
		if err != nil || len(locked) == 0 {
			return err
		}
		released, err := s.claim.ReleaseTarget(ctx, tx, id.Runtime())
		if err != nil {
			return err
		}
		ok = true
		return ingressclaim.RecordRelease(ctx, tx, s.history, released)
	})
	if err != nil {
		return false, fmt.Errorf("release the addresses of the deployment %s: %w", id, err)
	}
	return ok, nil
}
