package workerproject

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/project/internal/sqlgen"
)

const requestChildrenPhase = "request_children"

// RequestChildrenCandidates returns at most limit purging projects that have a child
// RequestChildren would change and whose last failure row of the phase request_children,
// after the last state change, is not within the backoff of base, at most maximum.
func (s *Store) RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ProjectID, error) {
	ids, err := s.q.RequestChildrenCandidates(ctx, s.deps.Pool, sqlgen.RequestChildrenCandidatesParams{
		BaseSeconds: base.Seconds(), MaxSeconds: maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the projects to request the children of: %w", err)
	}
	return ids, nil
}

// RequestChildren requests the end or the purge of the children of each purging project of ids,
// records each change and returns the projects whose children changed. The deployment groups,
// each deployment, the sessions, the networks, the model cards and the vfolders of a project are
// separate transactions, in this order: a deployment releases addresses under the locks of
// ingress gateway groups, which two deployments in one transaction could take in opposite orders.
// The project row is not locked, since a purging project does not go back. The Machines of the
// changed types are woken, those committed before an error too, and the completion row and the
// wake of the project are those of DeleteDeployments.
func (s *Store) RequestChildren(ctx context.Context, ids []entity.ProjectID) ([]entity.ProjectID, error) {
	woken := map[entity.Type]bool{}
	defer s.notify(woken)
	var changed []entity.ProjectID
	committed := 0
	for _, id := range ids {
		n, err := s.requestChildren(ctx, id, woken)
		committed += n
		if err == nil {
			err = s.completePhase(ctx, id, requestChildrenPhase)
		}
		if err != nil {
			woken[entity.ProjectKind{}.Type()] = committed > 0
			return nil, err
		}
		if n > 0 {
			changed = append(changed, id)
		}
	}
	return changed, nil
}

// requestChildren requests the children of one project, marks in woken the types it committed a
// change of and returns how many rows it committed a change of, with an error too.
func (s *Store) requestChildren(ctx context.Context, id entity.ProjectID, woken map[entity.Type]bool) (int, error) {
	groups, err := s.requestGroups(ctx, id)
	if err != nil {
		return 0, err
	}
	woken[deploymentgroup.Kind{}.Type()] = woken[deploymentgroup.Kind{}.Type()] || groups > 0
	deployments, err := s.requestDeployments(ctx, id)
	woken[deployment.Type()] = woken[deployment.Type()] || deployments > 0
	if err != nil {
		return groups + deployments, err
	}
	sessions, err := s.requestSessions(ctx, id)
	if err != nil {
		return groups + deployments, err
	}
	woken[session.Type()] = woken[session.Type()] || sessions > 0
	networks, err := s.requestNetworks(ctx, id)
	if err != nil {
		return groups + deployments + sessions, err
	}
	woken[network.Type()] = woken[network.Type()] || networks > 0
	cards, err := s.deleteModelCards(ctx, id)
	if err != nil {
		return groups + deployments + sessions + networks, err
	}
	folders, err := s.requestVFolders(ctx, id)
	if err != nil {
		return groups + deployments + sessions + networks + cards, err
	}
	woken[vfolder.Type()] = woken[vfolder.Type()] || folders > 0
	return groups + deployments + sessions + networks + cards + folders, nil
}

// requestGroups requests the termination of the deployment groups and returns how many.
func (s *Store) requestGroups(ctx context.Context, id entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		groups, err := s.q.LockChildGroups(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("lock the deployment groups of the project %s: %w", id, err)
		}
		if err := s.q.RequestGroupsTermination(ctx, tx, sqlgen.RequestGroupsTerminationParams{Ids: childUUIDs(groups), ProjectID: id}); err != nil {
			return fmt.Errorf("request the termination of the deployment groups of the project %s: %w", id, err)
		}
		for _, g := range groups {
			if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
				Target: g.Runtime(),
				From:   lifecycle.DesiredState(deployment.DesiredReady),
				To:     lifecycle.DesiredState(deployment.DesiredTerminated),
			}); err != nil {
				return err
			}
		}
		n = len(groups)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// requestDeployments requests the termination of the deployments, each in its own transaction,
// and returns how many were committed, with an error too.
func (s *Store) requestDeployments(ctx context.Context, id entity.ProjectID) (int, error) {
	list, err := s.q.ChildDeployments(ctx, s.deps.Pool, id)
	if err != nil {
		return 0, fmt.Errorf("read the deployments of the project %s: %w", id, err)
	}
	n := 0
	for _, d := range list {
		ok, err := s.requestDeployment(ctx, id, d)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	return n, nil
}

func (s *Store) requestDeployment(ctx context.Context, project entity.ProjectID, id entity.DeploymentID) (bool, error) {
	ok := false
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockChildDeployment(ctx, tx, sqlgen.LockChildDeploymentParams{ID: id, ProjectID: project})
		if err != nil {
			return fmt.Errorf("lock the deployment %s: %w", id, err)
		}
		if len(locked) == 0 {
			return nil
		}
		ok = true
		return s.deps.Deployments.Terminate(ctx, tx, id)
	})
	if err != nil {
		return false, err
	}
	return ok, nil
}

// requestSessions requests the end of the sessions, without a force, and returns how many.
func (s *Store) requestSessions(ctx context.Context, id entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		sessions, err := s.q.LockChildSessions(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("lock the sessions of the project %s: %w", id, err)
		}
		n = len(sessions)
		return s.deps.Sessions.Terminate(ctx, tx, sessions, false)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// requestNetworks requests the purge of the networks, those a session owns included, and
// returns how many.
func (s *Store) requestNetworks(ctx context.Context, id entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		networks, err := s.q.LockChildNetworks(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("lock the networks of the project %s: %w", id, err)
		}
		if err := s.q.RequestNetworksPurge(ctx, tx, sqlgen.RequestNetworksPurgeParams{Ids: childUUIDs(networks), ProjectID: id}); err != nil {
			return fmt.Errorf("request the purge of the networks of the project %s: %w", id, err)
		}
		targets := make([]entity.RuntimeID, 0, len(networks))
		for _, t := range networks {
			targets = append(targets, t.Runtime())
		}
		n = len(targets)
		return s.recordPurgeRequests(ctx, tx, targets)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// deleteModelCards deletes the model cards of the project with their nodes and returns how many.
func (s *Store) deleteModelCards(ctx context.Context, id entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		cards, err := s.q.DeleteProjectModelCards(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("delete the model cards of the project %s: %w", id, err)
		}
		for _, c := range cards {
			if err := s.graph.Teardown(ctx, tx, c.Runtime()); err != nil {
				return err
			}
		}
		n = len(cards)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// requestVFolders requests the purge of the vfolders and returns how many.
func (s *Store) requestVFolders(ctx context.Context, id entity.ProjectID) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		folders, err := s.q.LockChildVFolders(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("lock the vfolders of the project %s: %w", id, err)
		}
		if err := s.q.RequestVFoldersPurge(ctx, tx, sqlgen.RequestVFoldersPurgeParams{Ids: childUUIDs(folders), ProjectID: id}); err != nil {
			return fmt.Errorf("request the purge of the vfolders of the project %s: %w", id, err)
		}
		targets := make([]entity.RuntimeID, 0, len(folders))
		for _, f := range folders {
			targets = append(targets, f.Runtime())
		}
		n = len(targets)
		return s.recordPurgeRequests(ctx, tx, targets)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// childUUIDs returns the UUIDs of ids.
func childUUIDs[T interface{ UUID() uuid.UUID }](ids []T) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

func (s *Store) recordPurgeRequests(ctx context.Context, tx pgx.Tx, targets []entity.RuntimeID) error {
	for _, t := range targets {
		if err := s.history.RecordDesiredState(ctx, tx, history.DesiredStateChange{
			Target: t, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged,
		}); err != nil {
			return err
		}
	}
	return nil
}

// notify marks the Machine of each type of woken, after the commits: the loop of the project
// type does not wake another type, and wakes its own only for a call that returns results.
func (s *Store) notify(woken map[entity.Type]bool) {
	for _, t := range []entity.Type{
		deploymentgroup.Kind{}.Type(), deployment.Type(), session.Type(), network.Type(), vfolder.Type(),
		entity.ProjectKind{}.Type(),
	} {
		if woken[t] {
			s.deps.Wake.Notify(t)
		}
	}
}
