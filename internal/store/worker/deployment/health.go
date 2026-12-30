package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// HealthCandidates returns at most limit running replicas of a revision with a health check.
func (s *Store) HealthCandidates(ctx context.Context, in deployment.Scan[deployment.ReplicaKind]) ([]deployment.ReplicaID, error) {
	sc := candidates(nil, replicaUUIDs(in.Skip), in.Backoff, in.Limit)
	ids, err := s.q.ReplicaHealthCandidates(ctx, s.pool, sqlgen.ReplicaHealthCandidatesParams{
		Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
	if err != nil {
		return nil, fmt.Errorf("find the replicas to read the health of: %w", err)
	}
	return replicaIDs(ids), nil
}

// HealthTargets returns the kernel that serves the application of each running replica of ids
// that has one.
func (s *Store) HealthTargets(ctx context.Context, ids []deployment.ReplicaID) (map[deployment.ReplicaID]session.KernelTarget, error) {
	rows, err := s.q.ReplicaHealthTargets(ctx, s.pool, replicaUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("find the kernels of the replicas: %w", err)
	}
	out := make(map[deployment.ReplicaID]session.KernelTarget, len(rows))
	for _, r := range rows {
		out[replicaIDs([]uuid.UUID{r.ID})[0]] = session.KernelTarget{Name: r.KernelID.String(), EnvironmentID: r.ExecutionEnvironmentID}
	}
	return out, nil
}

// RecordHealth records the health of the replicas of reports whose health state differs from
// the one they have, and ends the failures of the read of the replicas of ids. A replica
// whose health check object is gone is left out. The states are read in one query, so reports
// that change nothing write nothing.
func (s *Store) RecordHealth(ctx context.Context, ids []deployment.ReplicaID, reports map[deployment.ReplicaID]session.KernelHealthReport) error {
	changed := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		recorded, err := s.q.ReplicaHealthRecorded(ctx, tx, sqlgen.ReplicaHealthRecordedParams{
			HealthKind: deployment.HealthCheckObjectKind, Ids: replicaUUIDs(ids)})
		if err != nil {
			return fmt.Errorf("read the health states of the replicas: %w", err)
		}
		for _, r := range recorded {
			id := replicaIDs([]uuid.UUID{r.TargetID})[0]
			report, ok := reports[id]
			if !ok || r.ObservedState == string(report.Health) {
				continue
			}
			// Record locks the object, so one a termination deleted meanwhile is not made again.
			key := runtimeobject.ObjectKey{Kind: deployment.HealthCheckObjectKind, ID: id.String()}
			res, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: string(report.Health), At: report.At})
			if err != nil {
				return err
			}
			changed = changed || res.Changed
		}
		return s.recordCompletions(ctx, tx, replicaRuntimes(replicaUUIDs(ids)), phaseKey{string(deployment.ReplicaRunning), deployment.PhaseObserveHealth})
	})
	if err != nil {
		return err
	}
	if changed {
		s.notify(deploymentGroupType())
	}
	return nil
}

// purgeReplicaObjects deletes the runtime objects of the replicas of ids, the health checks
// and the traffic labels, in the transaction that ends them.
func (s *Store) purgeReplicaObjects(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	targets := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range replicaIDs(ids) {
		targets = append(targets, id.Runtime())
	}
	if _, err := s.objects.PurgeTargets(ctx, tx, targets); err != nil {
		return fmt.Errorf("delete the runtime objects of the replicas: %w", err)
	}
	return nil
}
