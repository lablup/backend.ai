package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// CurrentDeployments returns the rows of the deployments of ids that exist.
func (s *Store) CurrentDeployments(ctx context.Context, ids []entity.DeploymentID) ([]deployment.Row, error) {
	rows, err := s.q.CurrentDeployments(ctx, s.pool, deploymentUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the deployments: %w", err)
	}
	out := make([]deployment.Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, deployment.Row{ID: r.ID.Runtime(), State: deployment.State(r.State), Desired: deployment.DesiredState(r.DesiredState)})
	}
	return out, nil
}

// DeploymentCandidates returns at most limit deployments that meet the condition of step and
// are not within the backoff of its phase.
func (s *Store) DeploymentCandidates(ctx context.Context, step deployment.Step, b deployment.Backoff, limit int) ([]entity.DeploymentID, error) {
	ids, err := s.deploymentScan(ctx, s.pool, step, candidates(nil, nil, b, limit))
	if err != nil {
		return nil, fmt.Errorf("find the deployments of %s from %s: %w", step.Phase, step.From, err)
	}
	return ids, nil
}

// deploymentScan runs the query of step with sc.
func (s *Store) deploymentScan(ctx context.Context, db sqlgen.DBTX, step deployment.Step, sc scan) ([]entity.DeploymentID, error) {
	switch step.Phase {
	case deployment.PhaseBeginDeploying:
		if step.From == deployment.StatePending {
			return s.q.StepBeginDeployingPending(ctx, db, sqlgen.StepBeginDeployingPendingParams{
				Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
		}
		return s.q.StepBeginDeployingReady(ctx, db, sqlgen.StepBeginDeployingReadyParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseBeginRollingBack:
		return s.q.StepBeginRollingBack(ctx, db, sqlgen.StepBeginRollingBackParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishDeploying:
		return s.q.StepFinishDeploying(ctx, db, sqlgen.StepFinishDeployingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishRollingBack:
		return s.q.StepFinishRollingBack(ctx, db, sqlgen.StepFinishRollingBackParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseBeginTerminating:
		return s.q.StepBeginTerminating(ctx, db, sqlgen.StepBeginTerminatingParams{
			FromState: string(step.From), Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishTerminating:
		return s.q.StepFinishTerminating(ctx, db, sqlgen.StepFinishTerminatingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseForce:
		return s.q.StepForce(ctx, db, sqlgen.StepForceParams{
			FromState: string(step.From), Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	}
	return nil, fmt.Errorf("no query for the phase %s", step.Phase)
}

// MoveDeployments moves the deployments of ids that are in step.From with step.Desired and
// meet the condition of step, and returns the moved ids. It records the moves, and for a
// rollback the failure with its code. A force ends the groups, the replicas and the sessions
// of the deployments in the same transaction.
func (s *Store) MoveDeployments(ctx context.Context, step deployment.Step, ids []entity.DeploymentID) ([]entity.DeploymentID, error) {
	var moved []entity.DeploymentID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockDeployments(ctx, tx, sqlgen.LockDeploymentsParams{
			Ids: deploymentUUIDs(ids), FromState: string(step.From), DesiredState: string(step.Desired)})
		if err != nil {
			return fmt.Errorf("lock the deployments: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		met, err := s.deploymentScan(ctx, tx, step, check(deploymentUUIDs(locked)))
		if err != nil {
			return fmt.Errorf("check the deployments of %s: %w", step.Phase, err)
		}
		if len(met) == 0 {
			return nil
		}
		changes, err := s.applyMove(ctx, tx, step, met)
		if err != nil {
			return err
		}
		moved = met
		return s.history.Record(ctx, tx, history.Changes{States: changes})
	})
	if err != nil {
		return nil, err
	}
	if len(moved) > 0 {
		s.notify(groupType(), replicaType(), sessionType(), deploymentGroupType())
	}
	return moved, nil
}

// applyMove writes the move of met and the effects that go with it, and returns the history
// rows.
func (s *Store) applyMove(ctx context.Context, tx pgx.Tx, step deployment.Step, met []entity.DeploymentID) ([]history.StateChange, error) {
	var changes []history.StateChange
	if step.Phase == deployment.PhaseForce {
		forced, err := s.forceChildren(ctx, tx, met)
		if err != nil {
			return nil, err
		}
		changes = forced
	}
	moved, err := s.q.MoveDeployments(ctx, tx, sqlgen.MoveDeploymentsParams{
		ToState: string(step.To), Ids: deploymentUUIDs(met), FromState: string(step.From)})
	if err != nil {
		return nil, fmt.Errorf("move the deployments of %s: %w", step.Phase, err)
	}
	if len(moved) != len(met) {
		return nil, fmt.Errorf("move the deployments of %s: %d of %d moved after the check", step.Phase, len(moved), len(met))
	}
	for _, id := range moved {
		if step.Phase == deployment.PhaseBeginRollingBack {
			changes = append(changes, withFailure(stateChange(id.Runtime(), string(step.From), string(step.To)),
				deployment.CodeDeployingTimeout, "the target revision was not ready within the deploying timeout"))
			continue
		}
		changes = append(changes, stateChange(id.Runtime(), string(step.From), string(step.To)))
	}
	return changes, nil
}

// forceChildren ends the replica groups, the replicas and the sessions of the deployments
// without an external call, and returns their history rows.
func (s *Store) forceChildren(ctx context.Context, tx pgx.Tx, ids []entity.DeploymentID) ([]history.StateChange, error) {
	groups, err := s.q.ForceGroups(ctx, tx, deploymentUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("end the replica groups: %w", err)
	}
	replicas, err := s.q.ForceReplicas(ctx, tx, deploymentUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("end the replicas: %w", err)
	}
	var changes []history.StateChange
	sessionGroups := make([]uuid.UUID, 0, len(groups))
	for _, g := range groups {
		changes = append(changes, stateChange(groupIDs([]uuid.UUID{g.ID})[0].Runtime(), g.FromState, string(deployment.GroupTerminated)))
		if g.SessionGroupID != nil {
			sessionGroups = append(sessionGroups, g.SessionGroupID.UUID())
		}
	}
	replicaList := make([]uuid.UUID, 0, len(replicas))
	for _, r := range replicas {
		changes = append(changes, stateChange(replicaIDs([]uuid.UUID{r.ID})[0].Runtime(), r.FromState, string(deployment.ReplicaTerminated)))
		replicaList = append(replicaList, r.ID)
	}
	if len(replicaList) > 0 {
		if err := s.purgeReplicaObjects(ctx, tx, replicaList); err != nil {
			return nil, err
		}
		sessions, err := s.q.UnfinishedSessionsOfReplicas(ctx, tx, replicaList)
		if err != nil {
			return nil, fmt.Errorf("find the sessions of the replicas: %w", err)
		}
		if len(sessions) > 0 {
			if err := s.collab.Sessions.Terminate(ctx, tx, sessions, true); err != nil {
				return nil, fmt.Errorf("end the sessions of the replicas: %w", err)
			}
		}
		// After the sessions, so that the locks are taken in the order of their end.
		if err := replicaallocation.New().Free(ctx, tx, replicaList); err != nil {
			return nil, err
		}
	}
	if len(sessionGroups) > 0 {
		if err := s.q.SoftDeleteSessionGroups(ctx, tx, sessionGroups); err != nil {
			return nil, fmt.Errorf("delete the session groups: %w", err)
		}
	}
	return changes, nil
}
