package workerdeployment

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// LabelCandidates returns at most limit replicas of state whose Pod is not recorded to have
// the label of their traffic.
func (s *Store) LabelCandidates(ctx context.Context, state deployment.ReplicaState, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error) {
	sc := candidates(nil, replicaUUIDs(in.Skip), in.Backoff, in.Limit)
	ids, err := s.q.ReplicaLabelCandidates(ctx, s.pool, sqlgen.ReplicaLabelCandidatesParams{
		LabelKind: deployment.TrafficLabelObjectKind, FromState: string(state), HoldSeconds: s.labelHold(),
		Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	if err != nil {
		return nil, fmt.Errorf("find the replicas to label: %w", err)
	}
	return replicaIDs(ids), nil
}

// BeginLabel reads the label of the replica as it is now, right before its write. ok is false
// when the replica left state, its session ended or a write of the other label is not confirmed
// yet. A write is recorded as unconfirmed first: a worker that stops before the record leaves a
// value that no traffic matches, so the replica is labelled again, and the other label is not
// written until that write is confirmed or has timed out.
func (s *Store) BeginLabel(ctx context.Context, state deployment.ReplicaState, id deployment.ReplicaID) (deployment.TrafficLabel, bool, error) {
	label := deployment.TrafficLabel{ID: id, Timeout: s.labelTimeout}
	found := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicas(ctx, tx, sqlgen.LockReplicasParams{Ids: []uuid.UUID{id.UUID()}, FromState: string(state)})
		if err != nil {
			return fmt.Errorf("lock the replica: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		rows, err := s.q.ReplicaLabelTarget(ctx, tx, sqlgen.ReplicaLabelTargetParams{
			ID: id.UUID(), FromState: string(state), LabelKind: deployment.TrafficLabelObjectKind, HoldSeconds: s.labelHold()})
		if err != nil {
			return fmt.Errorf("read the label of the replica: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		found = true
		r := rows[0]
		label.GroupID, label.Receiving = r.ReplicaGroupID, r.Receiving
		if r.KernelID.Valid {
			label.Kernel, label.EnvironmentID = r.KernelID.UUID.String(), r.ExecutionEnvironmentID
		} else if r.Receiving {
			// There is no Pod to label and nothing to record.
			return nil
		}
		at, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the clock: %w", err)
		}
		label.Marked = at.Time.Truncate(time.Microsecond)
		return s.saveLabel(ctx, tx, id, runtimeobject.Report{State: unconfirmedLabel(r.Receiving), At: label.Marked})
	})
	if err != nil {
		return deployment.TrafficLabel{}, false, err
	}
	return label, found, nil
}

// RecordLabel records the label written to the Pod of a replica read in state, or, with a
// failure, its failure row. The record is what was written, so a replica whose traffic changed
// meanwhile is a candidate again. It returns false when it wrote nothing: the replica is
// terminated, it failed and left state, or another write was begun since, as by the worker
// that took the lease.
func (s *Store) RecordLabel(ctx context.Context, state deployment.ReplicaState, label deployment.TrafficLabel, failed string) (bool, error) {
	recorded := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		live, err := s.q.LockUnfinishedReplicas(ctx, tx, []uuid.UUID{label.ID.UUID()})
		if err != nil {
			return fmt.Errorf("lock the replica: %w", err)
		}
		if len(live) == 0 || failed != "" && live[0].State != string(state) {
			return nil
		}
		held, err := s.q.LabelMarkHeld(ctx, tx, sqlgen.LabelMarkHeldParams{
			LabelKind: deployment.TrafficLabelObjectKind, ExternalID: label.ID.String(),
			ObservedState: unconfirmedLabel(label.Receiving), ObservedAt: pgtype.Timestamptz{Time: label.Marked, Valid: true}})
		if err != nil {
			return fmt.Errorf("read the mark of the label of the replica: %w", err)
		}
		if !held {
			return nil
		}
		recorded = true
		key := phaseKey{string(state), deployment.PhaseLabelTraffic}
		if failed != "" {
			return s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{
				failure(label.ID.Runtime(), key, deployment.CodeTrafficLabelFailed, failed)}})
		}
		at, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the clock: %w", err)
		}
		value := deployment.TrafficLabelNotReceiving
		if label.Receiving {
			value = deployment.TrafficLabelReceiving
		}
		if err := s.saveLabel(ctx, tx, label.ID, runtimeobject.Report{State: value, At: at.Time}); err != nil {
			return err
		}
		return s.recordCompletions(ctx, tx, []entity.RuntimeID{label.ID.Runtime()}, key)
	})
	if err != nil {
		return false, err
	}
	return recorded, nil
}

// unconfirmedLabel is the value a write of the label is recorded as before it is confirmed.
func unconfirmedLabel(receiving bool) string {
	if receiving {
		return deployment.TrafficLabelWriting
	}
	return deployment.TrafficLabelWritingNotReceiving
}

// saveLabel records report as the traffic label of the replica.
func (s *Store) saveLabel(ctx context.Context, tx pgx.Tx, id deployment.ReplicaID, report runtimeobject.Report) error {
	report.Key = runtimeobject.ObjectKey{Kind: deployment.TrafficLabelObjectKind, ID: id.String()}
	if _, err := s.objects.Register(ctx, tx, report.Key, id.Runtime()); err != nil {
		return err
	}
	_, err := s.objects.Record(ctx, tx, report)
	return err
}

// labelHold is how long, in seconds, an unconfirmed write holds its replica.
func (s *Store) labelHold() float64 { return (labelHoldTimeouts * s.labelTimeout).Seconds() }
