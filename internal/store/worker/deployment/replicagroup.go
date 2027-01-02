package workerdeployment

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// placing returns the execution environments that place their replicas, false while they are not
// read yet. Without environments there is none.
func (s *Store) placing() ([]uuid.UUID, bool) {
	if s.collab.Environments == nil {
		return []uuid.UUID{}, true
	}
	ids, loaded := s.collab.Environments.PlacingEnvironments()
	return uuidsOf(ids), loaded
}

// ApplyCandidates returns at most limit replica groups in from whose environment has to be
// applied: something changed or Options.ApplyRecheck has passed.
func (s *Store) ApplyCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	if _, loaded := s.placing(); !loaded || s.collab.Contents == nil {
		return nil, nil
	}
	sc := candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit)
	var out []uuid.UUID
	for {
		rows, err := s.applyScan(ctx, s.pool, from, sc)
		if err != nil {
			return nil, fmt.Errorf("find the replica groups to apply: %w", err)
		}
		if len(rows) == 0 {
			return groupIDs(out), nil
		}
		now, err := s.q.DatabaseClock(ctx, s.pool)
		if err != nil {
			return nil, fmt.Errorf("read the database clock: %w", err)
		}
		for _, r := range rows {
			// A group whose wanted values cannot be made is work too: applying it records why.
			if s.hasApply(r, now.Time) {
				out = append(out, r.ID)
			}
		}
		if len(out) >= in.Limit || len(rows) < in.Limit {
			return groupIDs(out[:min(len(out), in.Limit)]), nil
		}
		sc.after = uuid.NullUUID{UUID: rows[len(rows)-1].ID, Valid: true}
	}
}

// hasApply reports whether the group of r has an apply to do.
func (s *Store) hasApply(r sqlgen.EnvironmentGroupsRow, now time.Time) bool {
	w, err := s.wanted(r, now)
	if err != nil {
		return true
	}
	_, ok, err := s.asked(r, w)
	return err != nil || ok
}

func (s *Store) applyScan(ctx context.Context, db sqlgen.DBTX, from deployment.GroupState, sc scan) ([]sqlgen.EnvironmentGroupsRow, error) {
	environments, _ := s.placing()
	return s.q.EnvironmentGroups(ctx, db, sqlgen.EnvironmentGroupsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind, Environments: environments,
		FromState: string(from), LimitCode: deployment.CodeGroupLimit, Ids: sc.ids, After: sc.after, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// wantedGroup is what a group is to be applied with, and its mark.
type wantedGroup struct {
	apply  deployment.AppliedGroup
	record deployment.EnvironmentGroupRecord
}

// wanted is what a group is to be applied with now, and its mark.
func (s *Store) wanted(r sqlgen.EnvironmentGroupsRow, now time.Time) (wantedGroup, error) {
	var record deployment.EnvironmentGroupRecord
	none := wantedGroup{}
	if r.Observed != nil {
		if err := json.Unmarshal(r.Observed, &record); err != nil {
			return none, fmt.Errorf("read the mark of the replica group %s: %w", r.ID, err)
		}
	}
	number := deployment.GroupCounts{
		Primary: r.IsPrimary, Replacing: r.HasTargetGroup, Strategy: r.Strategy, Replicas: r.Replicas,
		DesiredCurrent: r.DesiredCurrentReplicaCount, DesiredTarget: r.DesiredTargetReplicaCount,
	}.Number()
	steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, number)
	if err != nil {
		return none, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	target := r.TargetRevisionID
	if !target.Valid {
		target = r.CurrentRevisionID
	}
	approved := number
	// The surge runs only while a revision replaces another one.
	if r.TargetRevisionID.Valid && r.CurrentRevisionID.Valid && r.TargetRevisionID.UUID != r.CurrentRevisionID.UUID && number > 0 {
		approved += steps.MaxSurge
	}
	return wantedGroup{record: record, apply: deployment.AppliedGroup{
		Target: entity.NewFieldID[deploymententity.RevisionKind](target.UUID), Replicas: number, Approved: approved,
		MaxSurge: steps.MaxSurge, MaxUnavailable: steps.MaxUnavailable, At: now,
	}}, nil
}

// environmentOf is the environment that runs the group: the one of its mark, or else the one of
// its resource group.
func (s *Store) environmentOf(r sqlgen.EnvironmentGroupsRow) (entity.ExecutionEnvironmentID, error) {
	var record deployment.EnvironmentGroupRecord
	if r.Observed != nil {
		if err := json.Unmarshal(r.Observed, &record); err != nil {
			return entity.ExecutionEnvironmentID{}, fmt.Errorf("read the mark of the replica group %s: %w", r.ID, err)
		}
	}
	// A mark with no call yet does not pin the environment.
	if record.EnvironmentID.IsZero() || record.ApplyingAt.IsZero() {
		return entity.NewID[entity.ExecutionEnvironmentKind](r.EnvironmentID), nil
	}
	return record.EnvironmentID, nil
}

// planned is one group of an apply: what to apply, or why it is not applied.
type planned struct {
	apply   deployment.GroupApply
	refusal *rejection
}

// PlanApplies makes the content of the replica groups of ids in from and marks them as run by
// their environment. A group that is refused or has to wait gets a failure row instead, and one
// of an environment in leftOut is only held. A group whose increase the usage limits refuse gets
// the failure row and, for a revision applied already, is applied with its approved number too.
// The caller applies the rest outside a transaction.
func (s *Store) PlanApplies(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID, leftOut []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error) {
	var out deployment.GroupApplies
	if _, loaded := s.placing(); !loaded || s.collab.Contents == nil {
		return out, nil
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(from)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		sc := check(locked)
		// limit_deferred is read with the backoff the candidates are chosen with.
		sc.base, sc.max = s.applyBackoff.Base.Seconds(), s.applyBackoff.Max.Seconds()
		rows, err := s.applyScan(ctx, tx, from, sc)
		if err != nil {
			return fmt.Errorf("check the replica groups to apply: %w", err)
		}
		now, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
		var c history.Changes
		for _, r := range rows {
			env, err := s.environmentOf(r)
			if err != nil {
				return err
			}
			if slices.Contains(leftOut, env) {
				out.Held = append(out.Held, groupIDs([]uuid.UUID{r.ID})[0])
				continue
			}
			p, err := s.planApply(ctx, tx, r, now.Time)
			if err != nil {
				return err
			}
			id := groupIDs([]uuid.UUID{r.ID})[0]
			if p.refusal != nil {
				out.Refused = append(out.Refused, id)
				c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseApply}, p.refusal.code, p.refusal.message))
			}
			if p.apply.Spec.Group == id {
				out.Applies = append(out.Applies, p.apply)
			}
		}
		return s.history.Record(ctx, tx, c)
	})
	if err != nil {
		return deployment.GroupApplies{}, err
	}
	return out, nil
}

// planApply plans one group; the zero plan is a group with nothing to apply.
func (s *Store) planApply(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, now time.Time) (planned, error) {
	var none planned
	w, err := s.wanted(r, now)
	if err != nil {
		return none, err
	}
	record := w.record
	next, due, err := s.asked(r, w)
	if err != nil || !due {
		return none, err
	}
	made, err := s.groupSpec(ctx, tx, r, next.apply)
	if err != nil || made.refusal != nil {
		return planned{refusal: made.refusal}, err
	}
	// refusal is the refusal of the usage limits of this plan.
	var refusal *rejection
	if !next.held {
		a := approvalOf(r, record, next.apply, made.spec)
		if refusal, err = s.approve(ctx, tx, r, a); err != nil {
			return none, err
		}
		if refusal == nil {
			keepApproval(&record, a)
			record.Refused = nil
		} else {
			record.Refused = &deployment.RefusedRequest{Target: w.apply.Target, Approved: w.apply.Approved}
			held, ok, err := limited(r, w)
			if err != nil {
				return none, err
			}
			if !ok {
				return planned{refusal: refusal}, s.keepRefusal(ctx, tx, r, groupMark{record: record, at: now})
			}
			next = held
			if made, err = s.groupSpec(ctx, tx, r, next.apply); err != nil || made.refusal != nil {
				return planned{refusal: refusal}, err
			}
		}
	}
	id := groupIDs([]uuid.UUID{r.ID})[0]
	env, err := s.environmentOf(r)
	if err != nil {
		return none, err
	}
	record.EnvironmentID = env
	switch {
	case next.rejudge:
		a := approvalOf(r, record, next.apply, made.spec)
		again, err := s.approve(ctx, tx, r, a)
		if err != nil || again != nil {
			return planned{refusal: refusal}, err
		}
		keepApproval(&record, a)
	case next.held && next.apply.Approved < r.ApprovedReplicaCount:
		// A held number below the approved one lowers what the group holds.
		if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: next.apply.Approved, ID: r.ID}); err != nil {
			return none, fmt.Errorf("lower the approved number of the replica group %s: %w", id, err)
		}
		record.ApprovedSurge = max(next.apply.Approved-next.apply.Replicas, 0)
	}
	// A refused plan with nothing new to send calls nothing, so that a failure of the call does
	// not end the count of the refusals.
	if refusal != nil && !s.due(record, next, now) {
		return planned{refusal: refusal}, s.keepRefusal(ctx, tx, r, groupMark{record: record, at: now})
	}
	record.ApplyingAt = now
	state, err := s.applyState(ctx, tx, id, record.Applied.Same(next.apply))
	if err != nil {
		return none, err
	}
	if err := s.mark(ctx, tx, id, groupMark{state: state, record: record, at: now}); err != nil {
		return none, err
	}
	apply := deployment.GroupApply{EnvironmentID: env, Spec: made.spec, Applied: next.apply, Held: next.held}
	return planned{apply: apply, refusal: refusal}, nil
}

// keepApproval keeps in the mark what an approval was judged with.
func keepApproval(record *deployment.EnvironmentGroupRecord, a approval) {
	record.ApprovedRevision, record.ApprovedDeviceMemory, record.ApprovedSurge = &a.apply.Target, a.memory, a.surge()
	record.Previous = a.previous
}

// keepRefusal marks a refused group that is not applied with what was refused. A group never
// called gets the mark for it alone.
func (s *Store) keepRefusal(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, m groupMark) error {
	id := groupIDs([]uuid.UUID{r.ID})[0]
	m.state = deployment.EnvironmentGroupRefused
	if r.Observed != nil {
		object, err := s.objects.Get(ctx, tx, groupKey(id))
		if err != nil {
			return fmt.Errorf("read the mark of the replica group %s: %w", id, err)
		}
		m.state = object.ObservedState
	}
	env, err := s.environmentOf(r)
	if err != nil {
		return err
	}
	m.record.EnvironmentID = env
	return s.mark(ctx, tx, id, m)
}

// groupResult is the content of a group, or why it is not applied.
type groupResult struct {
	spec    replicagroup.ReplicaGroupSpec
	refusal *rejection
}

// groupSpec makes the content a group is applied with: the target of want, and the current
// revision while it differs.
func (s *Store) groupSpec(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, want deployment.AppliedGroup) (groupResult, error) {
	out := groupResult{spec: replicagroup.ReplicaGroupSpec{
		Group: groupIDs([]uuid.UUID{r.ID})[0], Deployment: r.DeploymentID, Target: want.Target, ResourceGroup: r.ResourceGroupID,
		MaxSurge: want.MaxSurge, MaxUnavailable: want.MaxUnavailable,
	}}
	revisions := []uuid.UUID{want.Target.UUID()}
	if r.CurrentRevisionID.Valid && r.CurrentRevisionID.UUID != want.Target.UUID() {
		revisions = append(revisions, r.CurrentRevisionID.UUID)
	}
	for _, revision := range revisions {
		made, err := s.revisionSpec(ctx, tx, r, revision)
		if err != nil || made.refusal != nil {
			return groupResult{refusal: made.refusal}, err
		}
		out.spec.Revisions = append(out.spec.Revisions, made.spec)
	}
	return out, nil
}

// revisionResult is the content of one revision of a group, or why it is not applied.
type revisionResult struct {
	spec    replicagroup.RevisionSpec
	refusal *rejection
}

// revisionSpec reads a complete revision and makes its content.
func (s *Store) revisionSpec(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, revision uuid.UUID) (revisionResult, error) {
	var none revisionResult
	refuse := func(code, message string) revisionResult {
		return revisionResult{refusal: &rejection{code: code, message: message}}
	}
	facts := sqlgen.GroupScaleFactsRow{
		ID: r.ID, DeploymentID: r.DeploymentID, DomainID: r.DomainID, ProjectID: r.ProjectID, OwnerID: r.OwnerID,
		ResourceGroupID: r.ResourceGroupID, AgentSelectionPolicy: r.AgentSelectionPolicy, SessionGroupID: r.SessionGroupID,
	}
	// A group with no session group makes no session either.
	if facts.SessionGroupID == nil {
		facts.SessionGroupID = &entity.SessionGroupID{}
	}
	in, err := s.sessionInput(ctx, tx, facts, revision)
	if err != nil {
		return none, err
	}
	switch {
	case len(in.AgentIDs) > 0:
		return refuse(deployment.CodeGroupDesignatedAgents, "the deployment designates agents, and its execution environment chooses the nodes itself"), nil
	case in.ClusterSize > 1:
		return refuse(deployment.CodeGroupCluster, "a cluster of two or more containers is not run as a replica group"), nil
	}
	made, err := s.collab.Contents.Container(ctx, tx, r.DeploymentID, in)
	switch {
	case err != nil:
		return none, fmt.Errorf("make the content of the revision %s: %w", revision, err)
	case made.Refusal != "":
		return refuse(deployment.CodeGroupRefused, made.Refusal), nil
	case made.Waiting != "":
		return refuse(deployment.CodeGroupWaiting, made.Waiting), nil
	}
	return revisionResult{spec: replicagroup.RevisionSpec{
		Revision: entity.NewFieldID[deploymententity.RevisionKind](revision), Container: made.Spec,
		Cluster: replicagroup.ReplicaCluster{Size: in.ClusterSize, SingleNode: in.ClusterMode == "single-node"},
		Drain:   made.Drain,
	}}, nil
}

// groupMark is what is written to the mark of a group.
type groupMark struct {
	state  string
	record deployment.EnvironmentGroupRecord
	at     time.Time
}

// applyState is the state of the mark of a group about to be applied. A recheck of the same
// content keeps the state the mark has, so that it adds no observation to the history.
func (s *Store) applyState(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, same bool) (string, error) {
	if !same {
		return deployment.EnvironmentGroupApplying, nil
	}
	object, err := s.objects.Get(ctx, tx, groupKey(id))
	if err != nil {
		return "", fmt.Errorf("read the mark of the replica group %s: %w", id, err)
	}
	return object.ObservedState, nil
}

// mark registers the mark of a group when it has none and writes it.
func (s *Store) mark(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, m groupMark) error {
	key := groupKey(id)
	if _, err := s.objects.Register(ctx, tx, key, id.Runtime()); err != nil {
		return fmt.Errorf("mark the replica group %s: %w", id, err)
	}
	observed, err := json.Marshal(m.record)
	if err != nil {
		return fmt.Errorf("write the mark of the replica group %s: %w", id, err)
	}
	if _, err := s.objects.Record(ctx, tx, runtimeobject.Report{Key: key, State: m.state, At: m.at, Observed: observed}); err != nil {
		return fmt.Errorf("record the mark of the replica group %s: %w", id, err)
	}
	return nil
}

func groupKey(id deployment.ReplicaGroupID) runtimeobject.ObjectKey {
	return runtimeobject.ObjectKey{Kind: deployment.EnvironmentGroupObjectKind, ID: id.String()}
}

// markOf reads the mark of a group, false when it has none.
func (s *Store) markOf(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID) (deployment.EnvironmentGroupRecord, bool, error) {
	var record deployment.EnvironmentGroupRecord
	objects, err := s.objects.ByTarget(ctx, tx, id.Runtime())
	if err != nil {
		return record, false, fmt.Errorf("read the mark of the replica group %s: %w", id, err)
	}
	for _, object := range objects {
		if object.Key != groupKey(id) {
			continue
		}
		if err := json.Unmarshal(object.Observed, &record); err != nil {
			return record, false, fmt.Errorf("read the mark of the replica group %s: %w", id, err)
		}
		return record, true, nil
	}
	return record, false, nil
}

// RecordApplies records what the calls of the applies of groups in from gave. A group that left
// from meanwhile is not recorded; its deletion removes what the calls made.
func (s *Store) RecordApplies(ctx context.Context, from deployment.GroupState, results []deployment.GroupApplyResult) ([]deployment.ReplicaGroupID, error) {
	var out []deployment.ReplicaGroupID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ids := make([]deployment.ReplicaGroupID, len(results))
		for i, r := range results {
			ids[i] = r.Apply.Spec.Group
		}
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(from)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		now, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
		var c history.Changes
		var done []entity.RuntimeID
		for _, res := range results {
			id := res.Apply.Spec.Group
			if !slices.Contains(locked, id.UUID()) {
				continue
			}
			if res.Code != "" && res.Apply.Held {
				// A failure row of a held apply would end the count of the refusals.
				if err := s.markHeldFailure(ctx, tx, id, now.Time); err != nil {
					return err
				}
				continue
			}
			if res.Code != "" {
				c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseApply}, res.Code, res.Message))
				continue
			}
			record, marked, err := s.markOf(ctx, tx, id)
			if err != nil {
				return err
			}
			if !marked {
				continue
			}
			applied := res.Apply.Applied
			record.Applied, record.HeldFailedAt = &applied, nil
			if err := s.mark(ctx, tx, id, groupMark{state: deployment.EnvironmentGroupApplied, record: record, at: now.Time}); err != nil {
				return err
			}
			out = append(out, id)
			// A held number does not complete the phase: the reason and the attempts of the
			// refusal stay.
			if !res.Apply.Held {
				done = append(done, id.Runtime())
			}
		}
		if err := s.history.Record(ctx, tx, c); err != nil {
			return err
		}
		return s.recordCompletions(ctx, tx, done, phaseKey{string(from), deployment.PhaseApply})
	})
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		s.notify(groupType())
	}
	return out, nil
}

// markHeldFailure keeps in the mark when the call of a held apply failed.
func (s *Store) markHeldFailure(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, at time.Time) error {
	record, marked, err := s.markOf(ctx, tx, id)
	if err != nil || !marked {
		return err
	}
	object, err := s.objects.Get(ctx, tx, groupKey(id))
	if err != nil {
		return fmt.Errorf("read the mark of the replica group %s: %w", id, err)
	}
	record.HeldFailedAt = &at
	return s.mark(ctx, tx, id, groupMark{state: object.ObservedState, record: record, at: at})
}

// DueGroupDeletions returns at most limit marked groups that ended and whose environment has a
// deletion to do: the first one, or the confirmation once wait passed since it and since the last
// apply. It removes the marks of deleted execution environments.
func (s *Store) DueGroupDeletions(ctx context.Context, wait time.Duration, limit int) ([]deployment.DueGroupDeletion, error) {
	if err := s.removeLostGroups(ctx); err != nil {
		return nil, err
	}
	now, err := s.q.DatabaseClock(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("read the database clock: %w", err)
	}
	rows, err := s.q.EndedEnvironmentGroups(ctx, s.pool, sqlgen.EndedEnvironmentGroupsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind, DueBefore: pgtype.Timestamptz{Time: now.Time.Add(-wait), Valid: true}, Lim: lim(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the replica groups to delete: %w", err)
	}
	out := make([]deployment.DueGroupDeletion, 0, len(rows))
	for _, r := range rows {
		var record deployment.EnvironmentGroupRecord
		if err := json.Unmarshal(r.Observed, &record); err != nil {
			return nil, fmt.Errorf("read the mark of the replica group %s: %w", r.ID, err)
		}
		// Nothing was sent for a mark with no call, so there is nothing to delete.
		if record.ApplyingAt.IsZero() {
			if err := s.dropUncalledMark(ctx, groupIDs([]uuid.UUID{r.ID})[0]); err != nil {
				return nil, err
			}
			continue
		}
		out = append(out, deployment.DueGroupDeletion{
			ID: groupIDs([]uuid.UUID{r.ID})[0], EnvironmentID: record.EnvironmentID, Confirm: record.DeleteRequestedAt != nil,
			ApplyingAt: record.ApplyingAt, DeleteRequestedAt: record.DeleteRequestedAt,
		})
	}
	return out, nil
}

// dropUncalledMark removes the mark of a group that was never called.
func (s *Store) dropUncalledMark(ctx context.Context, id deployment.ReplicaGroupID) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.q.LockGroup(ctx, tx, id.UUID()); err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		record, marked, err := s.markOf(ctx, tx, id)
		if err != nil || !marked || !record.ApplyingAt.IsZero() {
			return err
		}
		return s.objects.Delete(ctx, tx, groupKey(id))
	})
	if err != nil {
		return fmt.Errorf("drop the mark of the replica group %s: %w", id, err)
	}
	s.notify(groupType())
	return nil
}

// RecordGroupDeletion records one pass over an ended group, under the lock of the group.
// GroupDeletionGone removes the mark when it did not change since due was read. Otherwise the
// time of the first accepted deletion is kept and the group is taken again after the others.
func (s *Store) RecordGroupDeletion(ctx context.Context, due deployment.DueGroupDeletion, result deployment.GroupDeletionResult) error {
	id := due.ID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.q.LockGroup(ctx, tx, id.UUID()); err != nil {
			return fmt.Errorf("lock the replica group: %w", err)
		}
		record, marked, err := s.markOf(ctx, tx, id)
		if err != nil || !marked {
			return err
		}
		unchanged := record.ApplyingAt.Equal(due.ApplyingAt) && sameTime(record.DeleteRequestedAt, due.DeleteRequestedAt)
		if result == deployment.GroupDeletionGone && unchanged {
			// No one asks about the group without its mark, so its replicas end with it.
			if err := s.endRuntimeReplicas(ctx, tx, id); err != nil {
				return err
			}
			return s.objects.Delete(ctx, tx, groupKey(id))
		}
		now, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
		if result != deployment.GroupDeletionFailed && record.DeleteRequestedAt == nil {
			record.DeleteRequestedAt = &now.Time
		}
		return s.mark(ctx, tx, id, groupMark{state: deployment.EnvironmentGroupDeleting, record: record, at: now.Time})
	})
	if err != nil {
		return fmt.Errorf("record the deletion of the replica group %s: %w", id, err)
	}
	s.notify(groupType())
	return nil
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
