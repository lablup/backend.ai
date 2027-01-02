package workerdeployment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// gpuMemorySlot is the slot a GPU is held with (`store/common/devicecount`).
const gpuMemorySlot = "cuda.mem"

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
			ID: groupIDs([]uuid.UUID{r.ID})[0], EnvironmentID: entity.NewID[entity.ExecutionEnvironmentKind](r.EnvironmentID), At: r.At.Time,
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
}

// RecordObservation records the replicas of the report of a group. The replicas are read once
// with no lock, and each one the report changes is recorded in a transaction of its own that
// holds the group first. A replica of the group that the report does not have ended.
func (s *Store) RecordObservation(ctx context.Context, group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) error {
	// An absent group right after an apply may not be made yet.
	if report.Absent {
		recent, err := s.recentlyApplied(ctx, group)
		if err != nil || recent {
			return err
		}
	}
	rows, err := s.q.RuntimeReplicas(ctx, s.pool, group.ID.UUID())
	if err != nil {
		return fmt.Errorf("read the replicas of the replica group %s: %w", group.ID, err)
	}
	changed := false
	var failed []error
	for _, o := range changedBy(group, report, rows) {
		done, err := s.recordReplica(ctx, o)
		if err != nil {
			failed = append(failed, fmt.Errorf("record the replica %s of the replica group %s: %w", o.runtimeID, group.ID, err))
		}
		changed = changed || done
	}
	if changed {
		s.notify(groupType(), replicaType(), deploymentType(), deploymentGroupType())
	}
	return errors.Join(failed...)
}

// changedBy are the observations of the report that differ from the replicas of rows.
func changedBy(group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport, rows []sqlgen.RuntimeReplicasRow) []observation {
	known := make(map[string]sqlgen.ObservedReplicaRow, len(rows))
	for _, r := range rows {
		known[r.RuntimeID] = sqlgen.ObservedReplicaRow(r)
	}
	present := make(map[string]bool, len(report.Replicas))
	out := make([]observation, 0, len(report.Replicas))
	add := func(o observation) {
		want, ok := valuesOf(o.report)
		if !ok || o.runtimeID == "" {
			return
		}
		row, found := known[o.runtimeID]
		if found && (row.State == string(deployment.ReplicaTerminated) || !differs(row, o.report, want.after(row.State))) {
			return
		}
		out = append(out, o)
	}
	for _, r := range report.Replicas {
		present[r.ID] = true
		add(observation{group: group, runtimeID: r.ID, report: &r})
	}
	for _, r := range rows {
		if !present[r.RuntimeID] {
			add(observation{group: group, runtimeID: r.RuntimeID})
		}
	}
	return out
}

// differs reports whether recording want and the report would write something of the replica.
func differs(row sqlgen.ObservedReplicaRow, report *replicagroup.ReplicaReport, want replicaValues) bool {
	if row.State != string(want.state) || row.Traffic != string(want.traffic) {
		return true
	}
	if report == nil {
		return false
	}
	if reasonOf(report) != row.Reason || (!row.StartedAt.Valid && report.StartedAt != nil) ||
		(row.AgentID == nil && !report.Agent.IsZero()) {
		return true
	}
	if want.state == deployment.ReplicaTerminated {
		return false
	}
	if health, ok := healthOf(report.State); ok && row.HasHealthCheck && row.Health != string(health) {
		return true
	}
	return !row.Allocated && (row.AgentID != nil || !report.Agent.IsZero())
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

// recordReplica records one observation and reports whether it changed the replica.
func (s *Store) recordReplica(ctx context.Context, o observation) (changed bool, err error) {
	want, _ := valuesOf(o.report)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		group, found, err := db.Optional(s.q.LockObservedGroup(ctx, tx, o.group.ID.UUID()))
		if err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		if !found {
			return nil
		}
		row, known, err := db.Optional(s.q.ObservedReplica(ctx, tx,
			sqlgen.ObservedReplicaParams{GroupID: o.group.ID.UUID(), RuntimeID: o.runtimeID}))
		switch {
		case err != nil:
			return fmt.Errorf("read the replica: %w", err)
		case !known:
			// A group that ended takes no new replica, as after a forced termination.
			if o.report == nil || group.State == string(deployment.GroupTerminated) || group.DeploymentState == string(deployment.StateTerminated) {
				return nil
			}
			changed, err = s.insertObserved(ctx, tx, observed{observation: o, want: want, deploymentID: group.DeploymentID})
			return err
		}
		// A replica does not come back, and an older answer does not overwrite a newer write.
		if row.State == string(deployment.ReplicaTerminated) || row.UpdatedAt.Time.After(o.group.At) ||
			!differs(row, o.report, want.after(row.State)) {
			return nil
		}
		changed, err = s.updateObserved(ctx, tx, observed{observation: o, want: want, deploymentID: group.DeploymentID, row: &row})
		return err
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// observed is one observation in its transaction: the values to write and the row, nil for a
// new replica.
type observed struct {
	observation
	want         replicaValues
	deploymentID entity.DeploymentID
	row          *sqlgen.ObservedReplicaRow
}

// placement is what the report says of the place of a replica of a revision.
type placement struct {
	revisionFound  bool
	wantsGPU       bool
	hasHealthCheck bool
	agent          uuid.NullUUID
}

// placementOf checks the revision and the agent of a report. A revision of another deployment
// and an agent of another environment are logged.
func (s *Store) placementOf(ctx context.Context, tx pgx.Tx, o observed) (placement, error) {
	var p placement
	revision, found, err := db.Optional(s.q.ObservedRevision(ctx, tx, sqlgen.ObservedRevisionParams{
		RevisionID: o.report.Revision.UUID(), DeploymentID: o.deploymentID}))
	if err != nil {
		return p, fmt.Errorf("read the revision of the replica: %w", err)
	}
	if found {
		p.revisionFound, p.wantsGPU, p.hasHealthCheck = true, revision.WantsGpu, revision.HasHealthCheck
	} else {
		slog.WarnContext(ctx, "the revision of a replica is not of the deployment",
			"replica_group", o.group.ID, "runtime_id", o.runtimeID, "revision", o.report.Revision)
	}
	if o.report.Agent.IsZero() {
		return p, nil
	}
	local, err := s.q.AgentOfEnvironment(ctx, tx, sqlgen.AgentOfEnvironmentParams{
		AgentID: o.report.Agent.UUID(), EnvironmentID: o.group.EnvironmentID.UUID()})
	if err != nil {
		return p, fmt.Errorf("check the agent of the replica: %w", err)
	}
	if !local {
		slog.WarnContext(ctx, "the agent of a replica is not of the execution environment",
			"replica_group", o.group.ID, "runtime_id", o.runtimeID, "agent", o.report.Agent)
		return p, nil
	}
	p.agent = uuid.NullUUID{UUID: o.report.Agent.UUID(), Valid: true}
	return p, nil
}

func timestampOf(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// endOf is when the replica ended: what the report tells, or else when it was asked.
func endOf(o observed) pgtype.Timestamptz {
	if o.report != nil && o.report.EndedAt != nil {
		return timestampOf(o.report.EndedAt)
	}
	return timestampOf(&o.group.At)
}

func (s *Store) insertObserved(ctx context.Context, tx pgx.Tx, o observed) (bool, error) {
	p, err := s.placementOf(ctx, tx, o)
	if err != nil || !p.revisionFound {
		return false, err
	}
	id, err := s.q.InsertObservedReplica(ctx, tx, sqlgen.InsertObservedReplicaParams{
		DeploymentID: o.deploymentID, ReplicaGroupID: o.group.ID.UUID(), RevisionID: o.report.Revision.UUID(),
		State: string(o.want.state), Traffic: string(o.want.traffic), RuntimeID: o.runtimeID, AgentID: p.agent,
		Reason: reasonOf(o.report), StartedAt: timestampOf(o.report.StartedAt),
		EndedAt: endOf(o),
	})
	if err != nil {
		return false, fmt.Errorf("add the replica: %w", err)
	}
	replica := replicaIDs([]uuid.UUID{id})[0]
	if o.want.state != deployment.ReplicaTerminated {
		if p.hasHealthCheck {
			if err := s.recordReadiness(ctx, tx, replica, o); err != nil {
				return false, err
			}
		}
		if err := s.allocate(ctx, tx, allocation{replica: id, placement: p, observed: o}); err != nil {
			return false, err
		}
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
	row := o.row
	want := o.want.after(row.State)
	o.want = want
	var p placement
	reason, startedAt := row.Reason, row.StartedAt
	if o.report != nil {
		var err error
		if p, err = s.placementOf(ctx, tx, o); err != nil {
			return false, err
		}
		reason = reasonOf(o.report)
		if !startedAt.Valid {
			startedAt = timestampOf(o.report.StartedAt)
		}
	}
	moved := row.State != string(want.state)
	traffic := row.Traffic != string(want.traffic)
	changed := moved || traffic || reason != row.Reason || startedAt.Valid != row.StartedAt.Valid ||
		(row.AgentID == nil && p.agent.Valid)
	if changed {
		err := s.q.UpdateObservedReplica(ctx, tx, sqlgen.UpdateObservedReplicaParams{
			ID: row.ID, State: string(want.state), Traffic: string(want.traffic), AgentID: p.agent, Reason: reason,
			StartedAt: startedAt, EndedAt: endOf(o),
		})
		if err != nil {
			return false, fmt.Errorf("write the replica: %w", err)
		}
	}
	replica := replicaIDs([]uuid.UUID{row.ID})[0]
	if want.state == deployment.ReplicaTerminated {
		if err := replicaallocation.New().Free(ctx, tx, []uuid.UUID{row.ID}); err != nil {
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
		// The quantities come from the reported revision.
		if !row.Allocated && p.revisionFound {
			if row.AgentID != nil {
				p.agent = uuid.NullUUID{UUID: row.AgentID.UUID(), Valid: true}
			}
			if err := s.allocate(ctx, tx, allocation{replica: row.ID, placement: p, observed: o}); err != nil {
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

// allocation is a replica whose place is to be recorded.
type allocation struct {
	replica   uuid.UUID
	placement placement
	observed  observed
}

// allocate records what a placed replica holds: the quantities its revision asks for and the GPU
// devices it got. While the agent, or the devices of a revision that asks for a GPU, are not
// known, nothing is recorded.
func (s *Store) allocate(ctx context.Context, tx pgx.Tx, a allocation) error {
	if !a.placement.agent.Valid {
		return nil
	}
	var devices []container.AllocatedDevice
	if got := a.observed.report.Allocation; got != nil {
		devices = got.Devices
	}
	if a.placement.wantsGPU && len(devices) == 0 {
		return nil
	}
	out := replicaallocation.Placement{Replica: a.replica}
	memory := new(big.Int)
	for _, d := range devices {
		device, known, err := db.Optional(s.q.ObservedDevice(ctx, tx, sqlgen.ObservedDeviceParams{
			AgentID: a.placement.agent.UUID, Driver: d.Driver, Pool: d.Pool, DeviceName: d.Name}))
		if err != nil {
			return fmt.Errorf("find the device of the replica: %w", err)
		}
		if !known {
			slog.WarnContext(ctx, "a device of a replica is not known yet",
				"replica_group", a.observed.group.ID, "runtime_id", a.observed.runtimeID, "device", d.Name)
			return nil
		}
		taken := device.Memory
		if d.SharedMemory != nil {
			taken = big.NewInt(*d.SharedMemory).String()
		}
		n, ok := new(big.Int).SetString(taken, 10)
		if !ok {
			return fmt.Errorf("the memory %q of the device %s is not a number", taken, d.Name)
		}
		memory.Add(memory, n)
		out.Devices = append(out.Devices, replicaallocation.Device{AgentDeviceID: device.ID, Memory: taken})
	}
	slots, err := s.q.ObservedRevisionSlots(ctx, tx, a.observed.report.Revision.UUID())
	if err != nil {
		return fmt.Errorf("read the resources of the revision: %w", err)
	}
	for _, slot := range slots {
		if slot.SlotName != gpuMemorySlot {
			out.Slots = append(out.Slots, replicaallocation.Slot{Name: slot.SlotName, Quantity: slot.Quantity})
		}
	}
	if len(out.Devices) > 0 {
		out.Slots = append(out.Slots, replicaallocation.Slot{Name: gpuMemorySlot, Quantity: memory.String()})
	}
	return replicaallocation.New().Record(ctx, tx, out)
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
	if err := replicaallocation.New().Free(ctx, tx, ids); err != nil {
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
