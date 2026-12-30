package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// CurrentGroups returns the rows of the replica groups of ids that exist.
func (s *Store) CurrentGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]deployment.GroupRow, error) {
	rows, err := s.q.CurrentReplicaGroups(ctx, s.pool, groupUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the replica groups: %w", err)
	}
	out := make([]deployment.GroupRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, deployment.GroupRow{ID: groupIDs([]uuid.UUID{r.ID})[0].Runtime(), State: deployment.GroupState(r.State)})
	}
	return out, nil
}

// GroupCandidates returns at most limit replica groups that meet the condition of step and
// are not within the backoff of its phase.
func (s *Store) GroupCandidates(ctx context.Context, step deployment.GroupStep, b deployment.Backoff, limit int) ([]deployment.ReplicaGroupID, error) {
	ids, err := s.groupScan(ctx, s.pool, step, candidates(nil, nil, b, limit))
	if err != nil {
		return nil, fmt.Errorf("find the replica groups of %s from %s: %w", step.Phase, step.From, err)
	}
	return groupIDs(ids), nil
}

func (s *Store) groupScan(ctx context.Context, db sqlgen.DBTX, step deployment.GroupStep, sc scan) ([]uuid.UUID, error) {
	switch step.Phase {
	case deployment.PhaseBeginDeploying:
		return s.q.GroupStepBeginDeploying(ctx, db, sqlgen.GroupStepBeginDeployingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishDeploying:
		return s.q.GroupStepFinishDeploying(ctx, db, sqlgen.GroupStepFinishDeployingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishRollingBack:
		return s.q.GroupStepFinishRollingBack(ctx, db, sqlgen.GroupStepFinishRollingBackParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseBeginTerminating:
		return s.q.GroupStepBeginTerminating(ctx, db, sqlgen.GroupStepBeginTerminatingParams{
			FromState: string(step.From), Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	case deployment.PhaseFinishTerminating:
		return s.q.GroupStepFinishTerminating(ctx, db, sqlgen.GroupStepFinishTerminatingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	}
	return nil, fmt.Errorf("no query for the phase %s", step.Phase)
}

// MoveGroups moves the replica groups of ids that are in step.From and meet the condition of
// step, and returns the moved ids. It records the moves.
func (s *Store) MoveGroups(ctx context.Context, step deployment.GroupStep, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error) {
	var moved []deployment.ReplicaGroupID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(step.From)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		met, err := s.groupScan(ctx, tx, step, check(locked))
		if err != nil {
			return fmt.Errorf("check the replica groups of %s: %w", step.Phase, err)
		}
		if len(met) == 0 {
			return nil
		}
		done, err := s.applyGroupMove(ctx, tx, step, met)
		if err != nil {
			return err
		}
		moved = groupIDs(done)
		if step.Phase == deployment.PhaseBeginTerminating {
			if err := s.pendGroupFrontends(ctx, tx, done); err != nil {
				return err
			}
		}
		changes := make([]history.StateChange, 0, len(done))
		for _, id := range moved {
			changes = append(changes, stateChange(id.Runtime(), string(step.From), string(step.To)))
		}
		return s.history.Record(ctx, tx, history.Changes{States: changes})
	})
	if err != nil {
		return nil, err
	}
	if len(moved) > 0 {
		s.notify(deploymentType(), replicaType())
	}
	return moved, nil
}

func (s *Store) applyGroupMove(ctx context.Context, tx pgx.Tx, step deployment.GroupStep, met []uuid.UUID) ([]uuid.UUID, error) {
	var (
		moved []uuid.UUID
		err   error
	)
	switch step.Phase {
	case deployment.PhaseBeginDeploying:
		moved, err = s.q.MoveGroupsToDeploying(ctx, tx, met)
	case deployment.PhaseFinishDeploying:
		moved, err = s.readyGroups(ctx, tx, met)
	case deployment.PhaseFinishRollingBack:
		moved, err = s.q.MoveGroupsToReadyRolledBack(ctx, tx, met)
	case deployment.PhaseBeginTerminating:
		moved, err = s.q.MoveGroupsToTerminating(ctx, tx, sqlgen.MoveGroupsToTerminatingParams{Ids: met, FromState: string(step.From)})
	case deployment.PhaseFinishTerminating:
		moved, err = s.finishGroups(ctx, tx, met)
	default:
		err = fmt.Errorf("no move for the phase %s", step.Phase)
	}
	if err != nil {
		return nil, fmt.Errorf("move the replica groups of %s: %w", step.Phase, err)
	}
	if len(moved) != len(met) {
		return nil, fmt.Errorf("move the replica groups of %s: %d of %d moved after the check", step.Phase, len(moved), len(met))
	}
	return moved, nil
}

// readyGroups moves the deploying groups to ready. The target revision of a primary group
// becomes the current revision of its deployment, which records the time on the revision.
func (s *Store) readyGroups(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]uuid.UUID, error) {
	if err := s.q.MarkGroupRevisionsCurrent(ctx, tx, ids); err != nil {
		return nil, fmt.Errorf("record the time the target revisions became current: %w", err)
	}
	return s.q.MoveGroupsToReady(ctx, tx, ids)
}

// pendGroupFrontends makes pending the frontends of the deployments of the replica groups ids,
// whose ratio changed.
func (s *Store) pendGroupFrontends(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	deployments, err := s.q.DeploymentsOfGroups(ctx, tx, ids)
	if err != nil {
		return fmt.Errorf("read the deployments of the replica groups: %w", err)
	}
	return s.claim.Pend(ctx, tx, deploymentUUIDs(deployments))
}

// finishGroups ends the terminating groups and soft deletes their session groups.
func (s *Store) finishGroups(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q.MoveGroupsToTerminated(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	moved := make([]uuid.UUID, 0, len(rows))
	sessionGroups := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		moved = append(moved, r.ID)
		sessionGroups = append(sessionGroups, r.SessionGroupID.UUID())
	}
	if err := s.q.SoftDeleteSessionGroups(ctx, tx, sessionGroups); err != nil {
		return nil, fmt.Errorf("delete the session groups: %w", err)
	}
	return moved, nil
}

// StepCandidates returns at most limit deploying replica groups that have a next step of the
// rolling deployment: the target revision settled at its count, and the current one has no more
// replicas than its count.
func (s *Store) StepCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	rows, err := s.stepScan(ctx, s.pool, candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the replica groups to step: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return groupIDs(ids), nil
}

func (s *Store) stepScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]sqlgen.GroupStepTargetsRow, error) {
	return s.q.GroupStepTargets(ctx, db, sqlgen.GroupStepTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// StepGroups sets the next counts of the rolling deployment on the deploying replica groups of
// ids. It returns the ids whose counts changed.
func (s *Store) StepGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error) {
	var changed []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(deployment.GroupDeploying)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.stepScan(ctx, tx, check(locked))
		if err != nil {
			return fmt.Errorf("check the replica groups to step: %w", err)
		}
		for _, r := range rows {
			next, err := nextCounts(r)
			if err != nil {
				return err
			}
			if next.Current == r.DesiredCurrentReplicaCount && next.Target == r.DesiredTargetReplicaCount {
				continue
			}
			if err := s.q.SetGroupCounts(ctx, tx, sqlgen.SetGroupCountsParams{Current: next.Current, Target: next.Target, ID: r.ID}); err != nil {
				return fmt.Errorf("set the counts of the replica group %s: %w", r.ID, err)
			}
			changed = append(changed, r.ID)
		}
		return s.recordCompletions(ctx, tx, groupRuntimes(changed), phaseKey{string(deployment.GroupDeploying), deployment.PhaseStep})
	})
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		s.notify(groupType())
	}
	return groupIDs(changed), nil
}

func nextCounts(r sqlgen.GroupStepTargetsRow) (deployment.Counts, error) {
	var surge, unavailable int32
	if r.Strategy == deployment.StrategyRolling {
		rolling, err := deployment.ParseRolling(r.StrategySettings)
		if err != nil {
			return deployment.Counts{}, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
		}
		surge, unavailable = rolling.MaxSurge.Surge(r.Replicas), rolling.MaxUnavailable.Unavailable(r.Replicas)
	}
	return deployment.NextRollingCounts(deployment.RollingStepInput{
		Replicas: r.Replicas, Surge: surge, Unavailable: unavailable,
		HasCurrent: r.HasCurrent, LiveCurrent: r.LiveCurrent, Target: r.DesiredTargetReplicaCount,
	}), nil
}

// AlignCandidates returns at most limit ready primary replica groups whose counts differ
// from the replica count of the deployment.
func (s *Store) AlignCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	rows, err := s.alignScan(ctx, s.pool, candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the replica groups to align: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return groupIDs(ids), nil
}

func (s *Store) alignScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]sqlgen.GroupAlignTargetsRow, error) {
	return s.q.GroupAlignTargets(ctx, db, sqlgen.GroupAlignTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// AlignGroups sets the counts of the ready primary replica groups of ids to the replica count
// of the deployment. It returns the ids whose counts changed.
func (s *Store) AlignGroups(ctx context.Context, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error) {
	var changed []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(deployment.GroupReady)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.alignScan(ctx, tx, check(locked))
		if err != nil {
			return fmt.Errorf("check the replica groups to align: %w", err)
		}
		for _, r := range rows {
			if err := s.q.SetGroupCounts(ctx, tx, sqlgen.SetGroupCountsParams{Current: r.Replicas, Target: 0, ID: r.ID}); err != nil {
				return fmt.Errorf("set the counts of the replica group %s: %w", r.ID, err)
			}
			changed = append(changed, r.ID)
		}
		return s.recordCompletions(ctx, tx, groupRuntimes(changed), phaseKey{string(deployment.GroupReady), deployment.PhaseAlign})
	})
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		s.notify(groupType())
	}
	return groupIDs(changed), nil
}
