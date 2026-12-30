package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ReplicaHit is a replica that meets the condition of a step. Failed is true when the move is
// a failure: a running replica whose session ended.
type ReplicaHit struct {
	ID     deployment.ReplicaID
	Failed bool
}

// CurrentReplicas returns the rows of the replicas of ids that exist.
func (s *Store) CurrentReplicas(ctx context.Context, ids []deployment.ReplicaID) ([]deployment.ReplicaRow, error) {
	rows, err := s.q.CurrentReplicas(ctx, s.pool, replicaUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the replicas: %w", err)
	}
	out := make([]deployment.ReplicaRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, deployment.ReplicaRow{ID: replicaIDs([]uuid.UUID{r.ID})[0].Runtime(), State: deployment.ReplicaState(r.State)})
	}
	return out, nil
}

// ReplicaCandidates returns at most limit replicas that meet the condition of step and are
// not within the backoff of its phase.
func (s *Store) ReplicaCandidates(ctx context.Context, step deployment.ReplicaStep, b deployment.Backoff, limit int) ([]deployment.ReplicaID, error) {
	hits, err := s.replicaScan(ctx, s.pool, step, candidates(nil, nil, b, limit))
	if err != nil {
		return nil, fmt.Errorf("find the replicas of %s from %s: %w", step.Phase, step.From, err)
	}
	ids := make([]deployment.ReplicaID, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids, nil
}

func (s *Store) replicaScan(ctx context.Context, db sqlgen.DBTX, step deployment.ReplicaStep, sc scan) ([]ReplicaHit, error) {
	switch step.Phase {
	case deployment.PhaseBeginRunning:
		ids, err := s.q.ReplicaStepBeginRunning(ctx, db, sqlgen.ReplicaStepBeginRunningParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
		return hits(ids), err
	case deployment.PhaseFailCreating:
		ids, err := s.q.ReplicaStepFailCreating(ctx, db, sqlgen.ReplicaStepFailCreatingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
		return hits(ids), err
	case deployment.PhaseBeginTerminating:
		rows, err := s.q.ReplicaStepBeginTerminating(ctx, db, sqlgen.ReplicaStepBeginTerminatingParams{
			FromState: string(step.From), Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
		out := make([]ReplicaHit, 0, len(rows))
		for _, r := range rows {
			out = append(out, ReplicaHit{ID: replicaIDs([]uuid.UUID{r.ID})[0], Failed: r.Failed.Bool})
		}
		return out, err
	case deployment.PhaseFinishTerminating:
		ids, err := s.q.ReplicaStepFinishTerminating(ctx, db, sqlgen.ReplicaStepFinishTerminatingParams{
			Ids: sc.ids, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
		return hits(ids), err
	}
	return nil, fmt.Errorf("no query for the phase %s", step.Phase)
}

func hits(ids []uuid.UUID) []ReplicaHit {
	out := make([]ReplicaHit, 0, len(ids))
	for _, id := range replicaIDs(ids) {
		out = append(out, ReplicaHit{ID: id})
	}
	return out
}

// MoveReplicas moves the replicas of ids that are in step.From and meet the condition of
// step, and returns the moved ids. It records the moves; a replica whose session ended before
// it ran, and a running one whose session ended, are recorded as failures with their code.
func (s *Store) MoveReplicas(ctx context.Context, step deployment.ReplicaStep, ids []deployment.ReplicaID) ([]deployment.ReplicaID, error) {
	var moved []deployment.ReplicaID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicas(ctx, tx, sqlgen.LockReplicasParams{Ids: replicaUUIDs(ids), FromState: string(step.From)})
		if err != nil {
			return fmt.Errorf("lock the replicas: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		met, err := s.replicaScan(ctx, tx, step, check(locked))
		if err != nil {
			return fmt.Errorf("check the replicas of %s: %w", step.Phase, err)
		}
		if len(met) == 0 {
			return nil
		}
		metIDs := make([]uuid.UUID, 0, len(met))
		for _, h := range met {
			metIDs = append(metIDs, h.ID.UUID())
		}
		done, err := s.applyReplicaMove(ctx, tx, step, metIDs)
		if err != nil {
			return err
		}
		moved = replicaIDs(done)
		// A move changes the traffic of a replica only to and from running.
		if step.To == deployment.ReplicaRunning || step.From == deployment.ReplicaRunning {
			if err := s.pendReplicaFrontends(ctx, tx, done); err != nil {
				return err
			}
		}
		groups, err := s.backoffGroups(ctx, tx, step, met)
		if err != nil {
			return err
		}
		return s.history.Record(ctx, tx, history.Changes{
			States: append(replicaChanges(step, met), groups.States...), Failures: groups.Failures})
	})
	if err != nil {
		return nil, err
	}
	if len(moved) > 0 {
		s.notify(groupType(), deploymentType(), deploymentGroupType())
	}
	return moved, nil
}

// pendReplicaFrontends makes pending the frontends of the deployments that move their traffic
// to a target replica group and whose replicas of ids changed their traffic. Outside a rollout
// the address does not change with the replicas.
func (s *Store) pendReplicaFrontends(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	deployments, err := s.q.RolloutDeploymentsOfReplicas(ctx, tx, ids)
	if err != nil {
		return fmt.Errorf("read the deployments of the replicas: %w", err)
	}
	return s.claim.Pend(ctx, tx, deploymentUUIDs(deployments))
}

// backoffGroups ties the backoff of the scaling of a group to its replicas: a replica that
// failed gives its group a failure row of the scale phase, and a replica that began running
// ends the failures of its group. A call adds one failure row to a group however many of its
// replicas failed, so the attempts of the row count the batches of failures, not the replicas.
// Only a group the worker scales (the primary or the target group, deploying or ready) gets
// a row.
func (s *Store) backoffGroups(ctx context.Context, tx pgx.Tx, step deployment.ReplicaStep, met []ReplicaHit) (history.Changes, error) {
	failedStep := step.Phase == deployment.PhaseFailCreating
	failed := make(map[uuid.UUID]bool, len(met))
	anyFailed := false
	ids := make([]uuid.UUID, 0, len(met))
	for _, h := range met {
		ids = append(ids, h.ID.UUID())
		failed[h.ID.UUID()] = failedStep || h.Failed
		anyFailed = anyFailed || failed[h.ID.UUID()]
	}
	if !anyFailed && step.To != deployment.ReplicaRunning {
		return history.Changes{}, nil
	}
	code, message := deployment.CodeReplicaSessionEnded, "the session of a replica ended"
	if failedStep {
		code, message = deployment.CodeReplicaStartFailed, "the session of a replica ended before it ran"
	}
	groups, err := s.q.GroupsOfReplicas(ctx, tx, ids)
	if err != nil {
		return history.Changes{}, fmt.Errorf("read the replica groups of the replicas: %w", err)
	}
	var c history.Changes
	var order []uuid.UUID
	state := make(map[uuid.UUID]string, len(groups))
	hit := make(map[uuid.UUID]bool, len(groups))
	for _, g := range groups {
		if _, ok := state[g.GroupID]; !ok {
			order = append(order, g.GroupID)
			state[g.GroupID] = g.GroupState
		}
		hit[g.GroupID] = hit[g.GroupID] || failed[g.ReplicaID]
	}
	byState := make(map[string][]entity.RuntimeID)
	for _, id := range order {
		target := groupIDs([]uuid.UUID{id})[0].Runtime()
		if hit[id] {
			c.Failures = append(c.Failures, failure(target, phaseKey{state[id], deployment.PhaseScale}, code, message))
		}
		byState[state[id]] = append(byState[state[id]], target)
	}
	if step.To != deployment.ReplicaRunning {
		return c, nil
	}
	for st, targets := range byState {
		done, err := s.completions(ctx, tx, targets, phaseKey{st, deployment.PhaseScale})
		if err != nil {
			return history.Changes{}, err
		}
		c.States = append(c.States, done...)
	}
	return c, nil
}

func (s *Store) applyReplicaMove(ctx context.Context, tx pgx.Tx, step deployment.ReplicaStep, met []uuid.UUID) ([]uuid.UUID, error) {
	var (
		moved []uuid.UUID
		err   error
	)
	switch step.To {
	case deployment.ReplicaRunning:
		moved, err = s.q.MoveReplicasToRunning(ctx, tx, met)
	case deployment.ReplicaTerminating:
		moved, err = s.q.MoveReplicasToTerminating(ctx, tx, sqlgen.MoveReplicasToTerminatingParams{Ids: met, FromState: string(step.From)})
	case deployment.ReplicaTerminated:
		moved, err = s.q.MoveReplicasToTerminated(ctx, tx, sqlgen.MoveReplicasToTerminatedParams{Ids: met, FromState: string(step.From)})
	case deployment.ReplicaCreating:
		err = fmt.Errorf("no step moves a replica to creating")
	}
	if err != nil {
		return nil, fmt.Errorf("move the replicas of %s: %w", step.Phase, err)
	}
	if len(moved) != len(met) {
		return nil, fmt.Errorf("move the replicas of %s: %d of %d moved after the check", step.Phase, len(moved), len(met))
	}
	if step.To == deployment.ReplicaTerminated {
		if err := s.purgeReplicaObjects(ctx, tx, moved); err != nil {
			return nil, err
		}
	}
	return moved, nil
}

func replicaChanges(step deployment.ReplicaStep, met []ReplicaHit) []history.StateChange {
	out := make([]history.StateChange, 0, len(met))
	for _, h := range met {
		from, to := string(step.From), string(step.To)
		switch {
		case step.Phase == deployment.PhaseFailCreating:
			out = append(out, withFailure(stateChange(h.ID.Runtime(), from, to), deployment.CodeReplicaStartFailed, "the session ended before it ran"))
		case h.Failed:
			out = append(out, withFailure(stateChange(h.ID.Runtime(), from, to), deployment.CodeReplicaSessionEnded, "the session of the replica ended"))
		default:
			out = append(out, stateChange(h.ID.Runtime(), from, to))
		}
	}
	return out
}

// TerminateCandidates returns at most limit terminating replicas whose session is still
// live and whose grace period passed, or that never ran. The grace period counts from the
// record of the label that stops the requests; a label that has failed for
// Options.LabelGiveUp counts as written at the end of that time.
func (s *Store) TerminateCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error) {
	ids, err := s.terminateScan(ctx, s.pool, candidates(nil, replicaUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the replicas to end the session of: %w", err)
	}
	return replicaIDs(ids), nil
}

func (s *Store) terminateScan(ctx context.Context, db sqlgen.DBTX, sc scan) ([]uuid.UUID, error) {
	return s.q.ReplicaTerminateTargets(ctx, db, sqlgen.ReplicaTerminateTargetsParams{
		Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim,
		LabelKind: deployment.TrafficLabelObjectKind, GiveUpSeconds: s.labelGiveUp.Seconds()})
}

// TerminateSessions asks the sessions of the terminating replicas of ids to end. It returns
// the ids it asked for.
func (s *Store) TerminateSessions(ctx context.Context, ids []deployment.ReplicaID) ([]deployment.ReplicaID, error) {
	var asked []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicas(ctx, tx, sqlgen.LockReplicasParams{Ids: replicaUUIDs(ids), FromState: string(deployment.ReplicaTerminating)})
		if err != nil {
			return fmt.Errorf("lock the replicas: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		due, err := s.terminateScan(ctx, tx, check(locked))
		if err != nil {
			return fmt.Errorf("check the replicas to end the session of: %w", err)
		}
		if len(due) == 0 {
			return nil
		}
		rows, err := s.q.SessionsToTerminate(ctx, tx, due)
		if err != nil {
			return fmt.Errorf("find the sessions of the replicas: %w", err)
		}
		sessions := make([]entity.SessionID, 0, len(rows))
		seen := make(map[uuid.UUID]struct{}, len(rows))
		for _, r := range rows {
			sessions = append(sessions, r.SessionID)
			if _, ok := seen[r.ID]; !ok {
				seen[r.ID] = struct{}{}
				asked = append(asked, r.ID)
			}
		}
		if len(sessions) > 0 {
			if err := s.collab.Sessions.Terminate(ctx, tx, sessions, false); err != nil {
				return fmt.Errorf("end the sessions of the replicas: %w", err)
			}
		}
		return s.recordCompletions(ctx, tx, replicaRuntimes(asked), phaseKey{string(deployment.ReplicaTerminating), deployment.PhaseTerminateSession})
	})
	if err != nil {
		return nil, err
	}
	if len(asked) > 0 {
		s.notify(sessionType())
	}
	return replicaIDs(asked), nil
}
