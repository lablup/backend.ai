package workerdeployment

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ReplaceSessionCandidates returns at most limit replica groups in from with replicas of
// sessions to end now, as their environment replaces them. A group that waits for the replicas
// of its environment is left out, and the scan goes on past it.
func (s *Store) ReplaceSessionCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	var out []uuid.UUID
	sc := candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit)
	for {
		rows, err := s.replacementScan(ctx, s.pool, from, sc)
		if err != nil {
			return nil, fmt.Errorf("find the replica groups whose sessions to end: %w", err)
		}
		for _, r := range rows {
			n, err := s.stopsOf(r)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				out = append(out, r.ID)
			}
		}
		if len(out) >= in.Limit || len(rows) < in.Limit {
			return groupIDs(out[:min(len(out), in.Limit)]), nil
		}
		sc.after = uuid.NullUUID{UUID: rows[len(rows)-1].ID, Valid: true}
	}
}

func (s *Store) replacementScan(ctx context.Context, db sqlgen.DBTX, from deployment.GroupState, sc scan) ([]sqlgen.SessionReplacementTargetsRow, error) {
	return s.q.SessionReplacementTargets(ctx, db, sqlgen.SessionReplacementTargetsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind,
		FromState: string(from), Ids: sc.ids, After: sc.after, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// stopsOf is the number of replicas of sessions of the group of r to end now.
func (s *Store) stopsOf(r sqlgen.SessionReplacementTargetsRow) (int32, error) {
	var record deployment.EnvironmentGroupRecord
	if err := json.Unmarshal(r.Observed, &record); err != nil {
		return 0, fmt.Errorf("read the mark of the replica group %s: %w", r.ID, err)
	}
	var current deploymententity.RevisionID
	if r.CurrentRevisionID.Valid {
		current = entity.NewFieldID[deploymententity.RevisionKind](r.CurrentRevisionID.UUID)
	}
	return deployment.DueSessionReplacement{
		Counts: deployment.GroupCounts{
			Primary: r.IsPrimary, Replacing: r.HasTargetGroup, Strategy: r.Strategy, Replicas: r.Replicas,
			DesiredCurrent: r.DesiredCurrentReplicaCount, DesiredTarget: r.DesiredTargetReplicaCount,
			Filling: !r.IsPrimary && !r.CurrentRevisionID.Valid,
		},
		Settings: r.StrategySettings, Record: record, Unsettled: !record.Settled(s.applyCallTimeout), Turning: record.Turning(s.applyCallTimeout), Current: current, ReadyApplied: r.ReadyApplied,
		Ready: r.Ready, Live: r.Live, Serving: r.Serving,
	}.Stop(), nil
}

// ReplaceSessions ends the replicas of sessions the replicas of the environment replace, of the
// replica groups of ids in from. The replica Machine then ends their sessions. It returns the
// ids it ended replicas of.
func (s *Store) ReplaceSessions(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) ([]deployment.ReplicaGroupID, error) {
	var changed []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(from)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.replacementScan(ctx, tx, from, check(locked))
		if err != nil {
			return fmt.Errorf("check the replica groups whose sessions to end: %w", err)
		}
		var states []history.StateChange
		var running []uuid.UUID
		for _, r := range rows {
			n, err := s.stopsOf(r)
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			victims, err := s.q.SessionReplicaVictims(ctx, tx, sqlgen.SessionReplicaVictimsParams{GroupID: r.ID, Lim: n})
			if err != nil {
				return fmt.Errorf("find the replicas of %s to end: %w", r.ID, err)
			}
			stopped, err := s.q.StopReplicas(ctx, tx, victims)
			if err != nil {
				return fmt.Errorf("end the replicas of %s: %w", r.ID, err)
			}
			for _, v := range stopped {
				states = append(states, stateChange(replicaIDs([]uuid.UUID{v.ID})[0].Runtime(), v.FromState, string(deployment.ReplicaTerminating)))
				if v.FromState == string(deployment.ReplicaRunning) {
					running = append(running, v.ID)
				}
			}
			changed = append(changed, r.ID)
		}
		if err := s.pendReplicaFrontends(ctx, tx, running); err != nil {
			return err
		}
		if err := s.history.Record(ctx, tx, history.Changes{States: states}); err != nil {
			return err
		}
		return s.recordCompletions(ctx, tx, groupRuntimes(changed), phaseKey{string(from), deployment.PhaseReplaceSessions})
	})
	if err != nil {
		return nil, err
	}
	if len(changed) > 0 {
		s.notify(replicaType(), deploymentType())
	}
	return groupIDs(changed), nil
}
