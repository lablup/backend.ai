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

// RecordHealth records the health of the replicas of reports whose health state or traffic
// differs from the report, gives the traffic to the healthy ones and takes it from the others,
// and ends the failures of the read of the replicas of ids. A replica that is not running or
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
		var differ []uuid.UUID
		for _, r := range recorded {
			report, ok := reports[replicaIDs([]uuid.UUID{r.TargetID})[0]]
			if ok && (r.ObservedState != string(report.Health) || deployment.Traffic(r.Traffic) != trafficOf(report.Health)) {
				differ = append(differ, r.TargetID)
			}
		}
		if len(differ) > 0 {
			if changed, err = s.applyHealth(ctx, tx, differ, reports); err != nil {
				return err
			}
		}
		return s.recordCompletions(ctx, tx, replicaRuntimes(replicaUUIDs(ids)), phaseKey{string(deployment.ReplicaRunning), deployment.PhaseObserveHealth})
	})
	if err != nil {
		return err
	}
	if changed {
		// The steps of the rollout and of the groups count the replicas that take traffic, and
		// the label of each follows its traffic.
		s.notify(groupType(), replicaType(), deploymentType(), deploymentGroupType())
	}
	return nil
}

// trafficOf is the traffic of a running replica with a health check in the health state.
func trafficOf(h session.KernelHealth) deployment.Traffic {
	if h == session.KernelHealthy {
		return deployment.TrafficActive
	}
	return deployment.TrafficInactive
}

// applyHealth records the reports of the replicas of ids and moves their traffic. It reports
// whether a health state or a traffic changed.
func (s *Store) applyHealth(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, reports map[deployment.ReplicaID]session.KernelHealthReport) (bool, error) {
	// The replicas are locked before their objects, as in the move that ends them.
	locked, err := s.q.LockReplicas(ctx, tx, sqlgen.LockReplicasParams{Ids: ids, FromState: string(deployment.ReplicaRunning)})
	if err != nil {
		return false, fmt.Errorf("lock the replicas: %w", err)
	}
	var reported, healthy []uuid.UUID
	changed := false
	for _, r := range locked {
		id := replicaIDs([]uuid.UUID{r})[0]
		report := reports[id]
		// Record locks the object, so one a termination deleted meanwhile is not made again.
		key := runtimeobject.ObjectKey{Kind: deployment.HealthCheckObjectKind, ID: id.String()}
		res, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: string(report.Health), At: report.At})
		if err != nil {
			return false, err
		}
		// A report older than the record moves nothing.
		if !res.Applied {
			continue
		}
		changed = changed || res.Changed
		reported = append(reported, r)
		if trafficOf(report.Health) == deployment.TrafficActive {
			healthy = append(healthy, r)
		}
	}
	if len(reported) == 0 {
		return false, nil
	}
	moved, err := s.q.SetReplicaTraffic(ctx, tx, sqlgen.SetReplicaTrafficParams{Ids: reported, HealthyIds: healthy})
	if err != nil {
		return false, fmt.Errorf("move the traffic of the replicas: %w", err)
	}
	return changed || len(moved) > 0, s.pendReplicaFrontends(ctx, tx, moved)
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
