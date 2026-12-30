package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
		LabelKind: deployment.TrafficLabelObjectKind, FromState: string(state),
		Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	if err != nil {
		return nil, fmt.Errorf("find the replicas to label: %w", err)
	}
	return replicaIDs(ids), nil
}

// LabelTargets returns the label of each replica of ids that is in state and has a live
// session.
func (s *Store) LabelTargets(ctx context.Context, state deployment.ReplicaState, ids []deployment.ReplicaID) ([]deployment.TrafficLabel, error) {
	rows, err := s.q.ReplicaLabelTargets(ctx, s.pool, sqlgen.ReplicaLabelTargetsParams{Ids: replicaUUIDs(ids), FromState: string(state)})
	if err != nil {
		return nil, fmt.Errorf("read the labels of the replicas: %w", err)
	}
	out := make([]deployment.TrafficLabel, 0, len(rows))
	for _, r := range rows {
		label := deployment.TrafficLabel{ID: replicaIDs([]uuid.UUID{r.ID})[0], GroupID: r.ReplicaGroupID, Receiving: r.Receiving}
		if r.KernelID.Valid {
			label.Kernel, label.EnvironmentID = r.KernelID.UUID.String(), r.ExecutionEnvironmentID
		}
		out = append(out, label)
	}
	return out, nil
}

// RecordLabels records the labels written to the Pods and the failures of the others, of
// replicas read in state. The record is what was written, so a replica whose traffic changed
// meanwhile is a candidate again. It returns the ids it recorded; a terminated replica is
// left out.
func (s *Store) RecordLabels(ctx context.Context, state deployment.ReplicaState, written []deployment.TrafficLabel, failed []deployment.TrafficLabelFailure) ([]deployment.ReplicaID, error) {
	ids := make([]uuid.UUID, 0, len(written)+len(failed))
	for _, l := range written {
		ids = append(ids, l.ID.UUID())
	}
	for _, f := range failed {
		ids = append(ids, f.ID.UUID())
	}
	var recorded []uuid.UUID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		live, err := s.q.LockUnfinishedReplicas(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("lock the replicas: %w", err)
		}
		states := make(map[uuid.UUID]string, len(live))
		for _, r := range live {
			states[r.ID] = r.State
		}
		at, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the clock: %w", err)
		}
		var done []entity.RuntimeID
		for _, l := range written {
			if _, ok := states[l.ID.UUID()]; !ok {
				continue
			}
			key := runtimeobject.ObjectKey{Kind: deployment.TrafficLabelObjectKind, ID: l.ID.String()}
			if _, err := s.objects.Register(ctx, tx, key, l.ID.Runtime()); err != nil {
				return err
			}
			value := deployment.TrafficLabelNotReceiving
			if l.Receiving {
				value = deployment.TrafficLabelReceiving
			}
			if _, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: value, At: at.Time}); err != nil {
				return err
			}
			recorded = append(recorded, l.ID.UUID())
			done = append(done, l.ID.Runtime())
		}
		changes := history.Changes{}
		changes.States, err = s.completions(ctx, tx, done, phaseKey{string(state), deployment.PhaseLabelTraffic})
		if err != nil {
			return err
		}
		for _, f := range failed {
			if states[f.ID.UUID()] != string(state) {
				continue
			}
			changes.Failures = append(changes.Failures, failure(f.ID.Runtime(), phaseKey{string(state), deployment.PhaseLabelTraffic},
				deployment.CodeTrafficLabelFailed, f.Message))
			recorded = append(recorded, f.ID.UUID())
		}
		return s.history.Record(ctx, tx, changes)
	})
	if err != nil {
		return nil, err
	}
	return replicaIDs(recorded), nil
}
