package workerdeployment

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ObservableGroups returns at most limit marked replica groups after after whose environment is
// to be asked about their replicas, in the order of their ids.
func (s *Store) ObservableGroups(ctx context.Context, after deployment.ReplicaGroupID, limit int) ([]deployment.ObservedGroup, error) {
	rows, err := s.q.ObservableGroups(ctx, s.pool, sqlgen.ObservableGroupsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind,
		After:     uuid.NullUUID{UUID: after.UUID(), Valid: !after.IsZero()}, Lim: lim(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the replica groups to observe: %w", err)
	}
	out := make([]deployment.ObservedGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, deployment.ObservedGroup{
			ID: groupIDs([]uuid.UUID{r.ID})[0], DeploymentID: r.DeploymentID, EnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](r.EnvironmentID), At: r.At.Time,
		})
	}
	return out, nil
}

// observation is one replica of a group as its environment reported it; nil report is a replica
// the environment does not have.
type observation struct {
	group     deployment.ObservedGroup
	runtimeID string
	report    *replicagroup.ReplicaReport
	// row is the record read before the transaction, nil for a replica with none.
	row *sqlgen.ObservedReplicaRow
}

// RecordObservation records the replicas of the report of a group. The replicas are read once
// with no lock, and each one there is something to write of is recorded in a transaction of its
// own that holds the group first. A replica of the group that the report does not have ends only
// once group.Gone has it; the result names every one that is missing.
func (s *Store) RecordObservation(ctx context.Context, group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) (deployment.ObservationResult, error) {
	var result deployment.ObservationResult
	// An absent group right after an apply may not be made yet.
	if report.Absent {
		recent, err := s.recentlyApplied(ctx, group)
		if err != nil || recent {
			return result, err
		}
	}
	// Before the replicas are recorded, so that one gone from the report is not counted while
	// the wait of the missing ones runs.
	turned, err := s.recordReported(ctx, group, report)
	if err != nil {
		return result, fmt.Errorf("record the report of the replica group %s: %w", group.ID, err)
	}
	reported := make([]string, 0, len(report.Replicas))
	for _, r := range report.Replicas {
		reported = append(reported, r.ID)
	}
	rows, err := s.q.RuntimeReplicas(ctx, s.pool, sqlgen.RuntimeReplicasParams{GroupID: group.ID.UUID(), Reported: reported})
	if err != nil {
		return result, fmt.Errorf("read the replicas of the replica group %s: %w", group.ID, err)
	}
	result.Missing = missingFrom(report, rows)
	changed := false
	var failed []error
	for _, o := range changedBy(group, report, rows) {
		done, err := s.recordPrepared(ctx, o, &result)
		if err != nil {
			failed = append(failed, fmt.Errorf("record the replica %s of the replica group %s: %w", o.runtimeID, group.ID, err))
		}
		changed = changed || done
	}
	if changed {
		s.notify(groupType(), replicaType(), deploymentType(), deploymentGroupType())
	}
	if turned && len(failed) == 0 {
		if err := s.recordTurnSeen(ctx, group); err != nil {
			failed = append(failed, fmt.Errorf("record the change of revision of the replica group %s: %w", group.ID, err))
		}
	}
	return result, errors.Join(failed...)
}

// recordReported keeps in the mark the ready replicas of report, and reports whether it is the
// first past a change of revision. It holds the group, as an apply reads the mark and writes it
// back whole under that lock.
func (s *Store) recordReported(ctx context.Context, group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) (bool, error) {
	var turned bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.q.LockGroup(ctx, tx, group.ID.UUID()); err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		if held, err := s.holdObservation(ctx, tx, group.Lease); err != nil || !held {
			return err
		}
		if err := s.q.RecordReportedReplicas(ctx, tx, sqlgen.RecordReportedReplicasParams{
			RuntimeIds: deployment.ReportedReady(report), AskedAt: pgtype.Timestamptz{Time: group.At, Valid: true},
			CallSeconds: s.applyCallTimeout.Seconds(), Observer: s.observer,
			GroupKind: deployment.EnvironmentGroupObjectKind, GroupID: group.ID.UUID().String(),
		}); err != nil {
			return err
		}
		pending, err := s.q.TurnPending(ctx, tx, sqlgen.TurnPendingParams{
			GroupKind: deployment.EnvironmentGroupObjectKind, GroupID: group.ID.UUID().String(),
			AskedAt: pgtype.Timestamptz{Time: group.At, Valid: true}, CallSeconds: s.applyCallTimeout.Seconds(),
		})
		turned = len(pending) > 0
		return err
	})
	return turned, err
}

// holdObservation locks the lease of the observation until the commit, false when it is not
// held with its term any more. The holder after it may have read the same list later and had
// nothing to write, so an older report is not kept.
func (s *Store) holdObservation(ctx context.Context, tx pgx.Tx, l worker.Lease) (bool, error) {
	if l.Name == "" {
		return true, nil
	}
	_, held, err := db.Optional(s.q.LockObservationLease(ctx, tx, sqlgen.LockObservationLeaseParams{Name: l.Name, Holder: l.Holder, Term: l.Term}))
	if err != nil {
		return false, fmt.Errorf("read the lease of the observation: %w", err)
	}
	return held, nil
}

// recordTurnSeen keeps in the mark that the replicas of a report past a change of revision are
// recorded.
func (s *Store) recordTurnSeen(ctx context.Context, group deployment.ObservedGroup) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.q.LockGroup(ctx, tx, group.ID.UUID()); err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		return s.q.RecordTurnSeen(ctx, tx, sqlgen.RecordTurnSeenParams{
			AskedAt: pgtype.Timestamptz{Time: group.At, Valid: true}, CallSeconds: s.applyCallTimeout.Seconds(),
			GroupKind: deployment.EnvironmentGroupObjectKind, GroupID: group.ID.UUID().String(),
		})
	})
}

// missingFrom are the replicas that have not ended and the report does not have.
func missingFrom(report replicagroup.ReplicaGroupReport, rows []sqlgen.RuntimeReplicasRow) []string {
	present := make(map[string]bool, len(report.Replicas))
	for _, r := range report.Replicas {
		present[r.ID] = true
	}
	var out []string
	for _, r := range rows {
		if !present[r.RuntimeID] && r.State != string(deployment.ReplicaTerminated) {
			out = append(out, r.RuntimeID)
		}
	}
	return out
}

// changedBy are the observations that may write something: those of the report that differ
// from the replicas of rows, and the replicas of group.Gone that it does not have.
func changedBy(group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport, rows []sqlgen.RuntimeReplicasRow) []observation {
	known := make(map[string]sqlgen.ObservedReplicaRow, len(rows))
	for _, r := range rows {
		known[r.RuntimeID] = sqlgen.ObservedReplicaRow(r)
	}
	out := make([]observation, 0, len(report.Replicas))
	add := func(o observation) {
		want, ok := valuesOf(o.report)
		if !ok || o.runtimeID == "" {
			return
		}
		if row, found := known[o.runtimeID]; found {
			if row.State == string(deployment.ReplicaTerminated) {
				return
			}
			to := write{want: want.after(row.State)}
			if o.report != nil {
				to.agent = !o.report.Agent.IsZero()
				to.allocation = to.agent || row.AgentID != nil
			}
			if !differs(row, o.report, to) {
				return
			}
			o.row = &row
		}
		out = append(out, o)
	}
	for _, r := range report.Replicas {
		add(observation{group: group, runtimeID: r.ID, report: &r})
	}
	for _, id := range missingFrom(report, rows) {
		if _, gone := group.Gone[id]; gone {
			add(observation{group: group, runtimeID: id})
		}
	}
	return out
}

// write is what there is to write of a known replica: the values, whether its agent is known and
// whether its allocation can be recorded.
type write struct {
	want       replicaValues
	agent      bool
	allocation bool
}

// differs reports whether recording to and the report would write something of the replica.
func differs(row sqlgen.ObservedReplicaRow, report *replicagroup.ReplicaReport, to write) bool {
	if row.State != string(to.want.state) || row.Traffic != string(to.want.traffic) {
		return true
	}
	if report == nil {
		return false
	}
	if reasonOf(report) != row.Reason || (!row.StartedAt.Valid && report.StartedAt != nil) || (row.AgentID == nil && to.agent) {
		return true
	}
	if to.want.state == deployment.ReplicaTerminated {
		return false
	}
	if health, ok := healthOf(report.State); ok && row.HasHealthCheck && row.Health != string(health) {
		return true
	}
	return !row.Allocated && to.allocation
}

func reasonOf(report *replicagroup.ReplicaReport) pgtype.Text {
	return pgtype.Text{String: report.Reason, Valid: report.Reason != ""}
}

// recentlyApplied reports whether an apply of the group began within AbsentWait of the question.
func (s *Store) recentlyApplied(ctx context.Context, group deployment.ObservedGroup) (bool, error) {
	recent := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		record, marked, err := s.markOf(ctx, tx, group.ID)
		recent = marked && record.ApplyingAt.Add(group.AbsentWait).After(group.At)
		return err
	})
	return recent, err
}

// replicaValues are the values a report gives a replica.
type replicaValues struct {
	state   deployment.ReplicaState
	traffic deployment.Traffic
}

// valuesOf are the state and the traffic of a reported replica; nil report is one that is gone.
// ok is false for a report that says nothing.
func valuesOf(report *replicagroup.ReplicaReport) (v replicaValues, ok bool) {
	v.traffic = deployment.TrafficInactive
	if report == nil {
		v.state = deployment.ReplicaTerminated
		return v, true
	}
	switch report.State {
	case replicagroup.ReplicaPending:
		v.state = deployment.ReplicaCreating
	case replicagroup.ReplicaRunning:
		v.state = deployment.ReplicaRunning
	case replicagroup.ReplicaReady:
		v.state, v.traffic = deployment.ReplicaRunning, deployment.TrafficActive
	case replicagroup.ReplicaTerminating:
		v.state = deployment.ReplicaTerminating
	case replicagroup.ReplicaTerminated, replicagroup.ReplicaLost:
		v.state = deployment.ReplicaTerminated
	case replicagroup.ReplicaUnknown:
		return v, false
	}
	return v, v.state != ""
}

// after are the values for a replica in the state: one that is ending does not run again.
func (v replicaValues) after(state string) replicaValues {
	if state == string(deployment.ReplicaTerminating) && v.state != deployment.ReplicaTerminated {
		return replicaValues{state: deployment.ReplicaTerminating, traffic: deployment.TrafficInactive}
	}
	return v
}

// prepared is what a report says of a replica, read before its transaction: its place and what
// it holds, nil while that cannot be recorded.
type prepared struct {
	placement
	allocation *replicaallocation.Placement
}

// recordPrepared reads what the report says of the replica and records it, when there is
// something to write.
func (s *Store) recordPrepared(ctx context.Context, o observation, result *deployment.ObservationResult) (bool, error) {
	want, _ := valuesOf(o.report)
	var p prepared
	if o.report != nil {
		var err error
		if p, err = s.readReport(ctx, o, result); err != nil {
			return false, err
		}
	}
	switch {
	case o.row != nil:
		to := write{want: want.after(o.row.State), agent: p.agent.Valid, allocation: p.allocation != nil}
		if !differs(*o.row, o.report, to) {
			return false, nil
		}
	// A replica with no record that ended long ago, or with no known end, may have been deleted
	// after its retention.
	case !p.revisionFound || (want.state == deployment.ReplicaTerminated &&
		(o.report.EndedAt == nil || o.group.At.Sub(*o.report.EndedAt) > o.group.EndedWindow)):
		return false, nil
	}
	return s.recordReplica(ctx, o, p)
}

// recordReplica records one observation and reports whether it changed the replica.
func (s *Store) recordReplica(ctx context.Context, o observation, p prepared) (changed bool, err error) {
	want, _ := valuesOf(o.report)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		group, found, err := db.Optional(s.q.LockObservedGroup(ctx, tx, o.group.ID.UUID()))
		if err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		if !found {
			return nil
		}
		// Without its mark the group is not asked about again, so a late answer writes nothing:
		// the writer that removes the mark ends the replicas under the same lock.
		if _, marked, err := s.markOf(ctx, tx, o.group.ID); err != nil || !marked {
			return err
		}
		row, known, err := db.Optional(s.q.ObservedReplica(ctx, tx,
			sqlgen.ObservedReplicaParams{GroupID: o.group.ID.UUID(), RuntimeID: o.runtimeID}))
		switch {
		case err != nil:
			return fmt.Errorf("read the replica: %w", err)
		case !known:
			// A group that ended takes no new replica, as after a forced termination.
			if o.report == nil || !p.revisionFound || group.State == string(deployment.GroupTerminated) ||
				group.DeploymentState == string(deployment.StateTerminated) {
				return nil
			}
			changed, err = s.insertObserved(ctx, tx, observed{observation: o, want: want, prepared: p, deploymentID: group.DeploymentID})
			return err
		}
		// A replica does not come back, and an older answer does not overwrite a newer write.
		if row.State == string(deployment.ReplicaTerminated) || row.UpdatedAt.Time.After(o.group.At) {
			return nil
		}
		o.row = &row
		changed, err = s.updateObserved(ctx, tx, observed{observation: o, want: want.after(row.State), prepared: p})
		return err
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// observed is one observation in its transaction.
type observed struct {
	observation
	prepared
	want         replicaValues
	deploymentID entity.DeploymentID
}

// placement is what the report says of the place of a replica of a revision.
type placement struct {
	revisionFound  bool
	wantsGPU       bool
	hasHealthCheck bool
	agent          uuid.NullUUID
}

// readReport reads what the report says of the replica. A revision of another deployment, an agent
// of another environment and a device that is not known are added to result.
func (s *Store) readReport(ctx context.Context, o observation, result *deployment.ObservationResult) (prepared, error) {
	var p prepared
	problem := func(cause deployment.ObservationCause, value string) {
		result.Problems = append(result.Problems, deployment.ObservationProblem{Cause: cause, Group: o.group.ID, RuntimeID: o.runtimeID, Value: value})
	}
	revision, found, err := db.Optional(s.q.ObservedRevision(ctx, s.pool, sqlgen.ObservedRevisionParams{
		RevisionID: o.report.Revision.UUID(), DeploymentID: o.group.DeploymentID}))
	if err != nil {
		return p, fmt.Errorf("read the revision of the replica: %w", err)
	}
	if found {
		p.revisionFound, p.wantsGPU, p.hasHealthCheck = true, revision.WantsGpu, revision.HasHealthCheck
	} else {
		problem(deployment.ObservationUnknownRevision, o.report.Revision.String())
	}
	if !o.report.Agent.IsZero() {
		local, err := s.q.AgentOfEnvironment(ctx, s.pool, sqlgen.AgentOfEnvironmentParams{
			AgentID: o.report.Agent.UUID(), EnvironmentID: o.group.EnvironmentID.UUID()})
		if err != nil {
			return p, fmt.Errorf("check the agent of the replica: %w", err)
		}
		if local {
			p.agent = uuid.NullUUID{UUID: o.report.Agent.UUID(), Valid: true}
		} else {
			problem(deployment.ObservationForeignAgent, o.report.Agent.String())
		}
	}
	agent := p.agent
	if o.row != nil && o.row.AgentID != nil {
		agent = uuid.NullUUID{UUID: o.row.AgentID.UUID(), Valid: true}
	}
	want, _ := valuesOf(o.report)
	// The quantities come from the reported revision.
	if !p.revisionFound || !agent.Valid || want.state == deployment.ReplicaTerminated || (o.row != nil && o.row.Allocated) {
		return p, nil
	}
	held, err := s.allocationOf(ctx, o.report, agent.UUID, p.wantsGPU)
	if held.unknownDevice != "" {
		problem(deployment.ObservationUnknownDevice, held.unknownDevice)
	}
	p.allocation = held.allocation
	return p, err
}

func timestampOf(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// endOf is when the replica ended: what the report tells, when it was first seen missing, or
// else when it was asked.
func endOf(o observed) pgtype.Timestamptz {
	if o.report != nil && o.report.EndedAt != nil {
		return timestampOf(o.report.EndedAt)
	}
	if first, ok := o.group.Gone[o.runtimeID]; ok && o.report == nil {
		return timestampOf(&first)
	}
	return timestampOf(&o.group.At)
}

func (s *Store) insertObserved(ctx context.Context, tx pgx.Tx, o observed) (bool, error) {
	id, err := s.q.InsertObservedReplica(ctx, tx, sqlgen.InsertObservedReplicaParams{
		DeploymentID: o.deploymentID, ReplicaGroupID: o.group.ID.UUID(), RevisionID: o.report.Revision.UUID(),
		State: string(o.want.state), Traffic: string(o.want.traffic), RuntimeID: o.runtimeID, AgentID: o.agent,
		Reason: reasonOf(o.report), StartedAt: timestampOf(o.report.StartedAt), EndedAt: endOf(o),
	})
	if err != nil {
		return false, fmt.Errorf("add the replica: %w", err)
	}
	replica := replicaIDs([]uuid.UUID{id})[0]
	if o.hasHealthCheck && o.want.state != deployment.ReplicaTerminated {
		if err := s.recordReadiness(ctx, tx, replica, o); err != nil {
			return false, err
		}
	}
	if err := s.allocate(ctx, tx, id, o); err != nil {
		return false, err
	}
	if o.want.state == deployment.ReplicaRunning {
		if err := s.pendReplicaFrontends(ctx, tx, []uuid.UUID{id}); err != nil {
			return false, err
		}
	}
	return true, s.history.Record(ctx, tx, history.Changes{
		States: []history.StateChange{stateChange(replica.Runtime(), "", string(o.want.state))}})
}

func (s *Store) updateObserved(ctx context.Context, tx pgx.Tx, o observed) (bool, error) {
	row, want := o.row, o.want
	reason, startedAt := row.Reason, row.StartedAt
	if o.report != nil {
		reason = reasonOf(o.report)
		if !startedAt.Valid {
			startedAt = timestampOf(o.report.StartedAt)
		}
	}
	moved := row.State != string(want.state)
	traffic := row.Traffic != string(want.traffic)
	changed := moved || traffic || reason != row.Reason || startedAt.Valid != row.StartedAt.Valid ||
		(row.AgentID == nil && o.agent.Valid)
	if changed {
		err := s.q.UpdateObservedReplica(ctx, tx, sqlgen.UpdateObservedReplicaParams{
			ID: row.ID, State: string(want.state), Traffic: string(want.traffic), AgentID: o.agent, Reason: reason,
			StartedAt: startedAt, EndedAt: endOf(o),
		})
		if err != nil {
			return false, fmt.Errorf("write the replica: %w", err)
		}
	}
	replica := replicaIDs([]uuid.UUID{row.ID})[0]
	if want.state == deployment.ReplicaTerminated {
		if err := s.allocations.Free(ctx, tx, []uuid.UUID{row.ID}); err != nil {
			return false, err
		}
		if err := s.purgeReplicaObjects(ctx, tx, []uuid.UUID{row.ID}); err != nil {
			return false, err
		}
	} else if o.report != nil {
		if row.HasHealthCheck {
			if err := s.recordReadiness(ctx, tx, replica, o); err != nil {
				return false, err
			}
		}
		if !row.Allocated {
			if err := s.allocate(ctx, tx, row.ID, o); err != nil {
				return false, err
			}
		}
	}
	if !changed {
		return false, nil
	}
	if traffic || (moved && (want.state == deployment.ReplicaRunning || row.State == string(deployment.ReplicaRunning))) {
		if err := s.pendReplicaFrontends(ctx, tx, []uuid.UUID{row.ID}); err != nil {
			return false, err
		}
	}
	if !moved {
		return true, nil
	}
	return true, s.history.Record(ctx, tx, history.Changes{
		States: []history.StateChange{stateChange(replica.Runtime(), row.State, string(want.state))}})
}

// healthOf is the health a reported state tells of a replica with a health check: a replica
// that is not running yet, or no more, has none to tell.
func healthOf(state replicagroup.ReplicaState) (session.KernelHealth, bool) {
	switch state {
	case replicagroup.ReplicaReady:
		return session.KernelHealthy, true
	case replicagroup.ReplicaRunning:
		return session.KernelUnhealthy, true
	case replicagroup.ReplicaPending, replicagroup.ReplicaTerminating, replicagroup.ReplicaTerminated,
		replicagroup.ReplicaLost, replicagroup.ReplicaUnknown:
		return "", false
	}
	return "", false
}

// recordReadiness records the reported readiness as the health of the replica, where the health
// of every replica is read, when it differs from the one it has. A replica of a revision with
// no health check has none, as one made with a session.
func (s *Store) recordReadiness(ctx context.Context, tx pgx.Tx, id deployment.ReplicaID, o observed) error {
	health, ok := healthOf(o.report.State)
	if !ok || (o.row != nil && o.row.Health == string(health)) {
		return nil
	}
	key := runtimeobject.ObjectKey{Kind: deployment.HealthCheckObjectKind, ID: id.String()}
	if _, err := s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
		return fmt.Errorf("register the health of the replica: %w", err)
	}
	if _, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: string(health), At: o.group.At}); err != nil {
		return fmt.Errorf("record the health of the replica: %w", err)
	}
	return nil
}

// holding is what a replica holds, nil while the devices of a revision that asks for a GPU are
// not known; unknownDevice names a reported device the agent has no record of.
type holding struct {
	allocation    *replicaallocation.Placement
	unknownDevice string
}

// allocationOf is what a replica on the agent holds: the quantities its revision asks for and
// the GPU devices it got.
func (s *Store) allocationOf(ctx context.Context, report *replicagroup.ReplicaReport, agent uuid.UUID, wantsGPU bool) (holding, error) {
	var devices []container.AllocatedDevice
	if got := report.Allocation; got != nil {
		devices = got.Devices
	}
	if wantsGPU && len(devices) == 0 {
		return holding{}, nil
	}
	out := &replicaallocation.Placement{}
	memory := new(big.Int)
	for _, d := range devices {
		device, known, err := db.Optional(s.q.ObservedDevice(ctx, s.pool, sqlgen.ObservedDeviceParams{
			AgentID: agent, Driver: d.Driver, Pool: d.Pool, DeviceName: d.Name}))
		if err != nil {
			return holding{}, fmt.Errorf("find the device of the replica: %w", err)
		}
		if !known {
			return holding{unknownDevice: d.Name}, nil
		}
		taken := device.Memory
		if d.SharedMemory != nil {
			taken = big.NewInt(*d.SharedMemory).String()
		}
		n, ok := new(big.Int).SetString(taken, 10)
		if !ok {
			return holding{}, fmt.Errorf("the memory %q of the device %s is not a number", taken, d.Name)
		}
		memory.Add(memory, n)
		out.Devices = append(out.Devices, replicaallocation.Device{AgentDeviceID: device.ID, Memory: taken})
	}
	slots, err := s.q.ObservedRevisionSlots(ctx, s.pool, report.Revision.UUID())
	if err != nil {
		return holding{}, fmt.Errorf("read the resources of the revision: %w", err)
	}
	for _, slot := range slots {
		if slot.SlotName != resourceopts.SlotCudaMem {
			out.Slots = append(out.Slots, replicaallocation.Slot{Name: slot.SlotName, Quantity: slot.Quantity})
		}
	}
	if len(out.Devices) > 0 {
		out.Slots = append(out.Slots, replicaallocation.Slot{Name: resourceopts.SlotCudaMem, Quantity: memory.String()})
	}
	return holdingOf(out), nil
}

// holdingOf is the holding of what was read: nothing to record, as for a revision with no
// resource slot, is not a difference from a replica with no allocation.
func holdingOf(p *replicaallocation.Placement) holding {
	if len(p.Slots) == 0 && len(p.Devices) == 0 {
		return holding{}
	}
	return holding{allocation: p}
}

// allocate records what the replica holds, when that is known.
func (s *Store) allocate(ctx context.Context, tx pgx.Tx, id uuid.UUID, o observed) error {
	if o.allocation == nil || o.want.state == deployment.ReplicaTerminated {
		return nil
	}
	held := *o.allocation
	held.Replica = id
	return s.allocations.Record(ctx, tx, held)
}

// endRuntimeReplicas ends the replicas of a group that its environment no longer has.
func (s *Store) endRuntimeReplicas(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID) error {
	if _, _, err := db.Optional(s.q.LockObservedGroup(ctx, tx, id.UUID())); err != nil {
		return fmt.Errorf("lock the replica group: %w", err)
	}
	rows, err := s.q.EndRuntimeReplicas(ctx, tx, id.UUID())
	if err != nil {
		return fmt.Errorf("end the replicas of the replica group %s: %w", id, err)
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	var c history.Changes
	for _, r := range rows {
		ids = append(ids, r.ID)
		c.States = append(c.States, stateChange(replicaIDs([]uuid.UUID{r.ID})[0].Runtime(), r.FromState, string(deployment.ReplicaTerminated)))
	}
	if err := s.allocations.Free(ctx, tx, ids); err != nil {
		return err
	}
	if err := s.purgeReplicaObjects(ctx, tx, ids); err != nil {
		return err
	}
	return s.history.Record(ctx, tx, c)
}

// removeLostGroups removes the marks of the groups of deleted execution environments. No one
// asks about such a group any more, so its replicas end with the mark.
func (s *Store) removeLostGroups(ctx context.Context) error {
	ids, err := s.q.LostEnvironmentGroups(ctx, s.pool, deployment.EnvironmentGroupObjectKind)
	if err != nil {
		return fmt.Errorf("find the groups of the deleted execution environments: %w", err)
	}
	for _, id := range groupIDs(ids) {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if err := s.endRuntimeReplicas(ctx, tx, id); err != nil {
				return err
			}
			// The environment is gone, and nothing holds the approved number any more.
			if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: 0, ID: id.UUID()}); err != nil {
				return fmt.Errorf("drop the approved number: %w", err)
			}
			return s.objects.Delete(ctx, tx, groupKey(id))
		})
		if err != nil {
			return fmt.Errorf("remove the mark of the replica group %s: %w", id, err)
		}
	}
	if len(ids) > 0 {
		s.notify(groupType(), replicaType(), deploymentType(), deploymentGroupType())
	}
	return nil
}
