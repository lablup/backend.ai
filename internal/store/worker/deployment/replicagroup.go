package workerdeployment

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// replicaEnvironments are the ids of executionenvironment.ReplicaEnvironments as the queries
// take them.
type replicaEnvironments struct {
	placing []uuid.UUID
	// built is null when every environment is taken as built.
	built []uuid.UUID
}

// environments returns the environments of one view, false while they are not read yet. Without
// a registry none places replicas and every one is taken as built.
func (s *Store) environments() (replicaEnvironments, bool) {
	if s.collab.Environments == nil {
		return replicaEnvironments{placing: []uuid.UUID{}}, true
	}
	got, loaded := s.collab.Environments.ReplicaEnvironments()
	return replicaEnvironments{placing: uuidsOf(got.Placing), built: uuidsOf(got.Built)}, loaded
}

// notStarted reports whether the group of r is of an environment with no runtime here and has run
// neither as sessions nor in an environment: it starts as neither.
func notStarted(r sqlgen.EnvironmentGroupsRow) bool {
	return r.EnvironmentUnbuilt && r.Observed == nil && !r.HasSessionReplicas
}

// ApplyCandidates returns at most limit replica groups in from whose environment has to be
// applied: something changed or Options.ApplyRecheck has passed. The environments take turns,
// so that the groups of one that does not answer leave room for those of the others. With more
// than one environment each is read apart, from one picked at random, up to its limit.
func (s *Store) ApplyCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	if _, loaded := s.environments(); !loaded || s.collab.Contents == nil {
		return nil, nil
	}
	ids, err := s.q.EnvironmentIDs(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("read the execution environments: %w", err)
	}
	// One read of every group while there is one environment.
	parts := []pgtype.Text{{}}
	if len(ids) > 1 {
		start := rand.IntN(len(ids))
		parts = parts[:0]
		for _, id := range slices.Concat(ids[start:], ids[:start]) {
			parts = append(parts, pgtype.Text{String: id.String(), Valid: true})
		}
	}
	var due turns
	for _, part := range parts {
		// Each further environment gets no turn once as many as the limit have a group.
		if len(due.order) >= in.Limit {
			break
		}
		sc := candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit)
		sc.environment = part
		if err := s.dueGroups(ctx, from, sc, &due); err != nil {
			return nil, err
		}
	}
	got := due.take(in.Limit)
	slices.SortFunc(got, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return groupIDs(got), nil
}

// dueGroups adds to due the groups of the scan that have an apply to do, and stops once it
// added as many as the limit of the scan.
func (s *Store) dueGroups(ctx context.Context, from deployment.GroupState, sc scan, due *turns) error {
	limit, found := int(sc.lim), 0
	for {
		rows, err := s.applyScan(ctx, s.pool, from, sc)
		if err != nil {
			return fmt.Errorf("find the replica groups to apply: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		now, err := s.q.DatabaseClock(ctx, s.pool)
		if err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
		for _, r := range rows {
			// A group whose wanted values cannot be made is work too: applying it records why.
			if !notStarted(r) && !s.hasApply(r, now.Time) {
				continue
			}
			env, err := s.environmentOf(r)
			if err != nil {
				env = entity.ExecutionEnvironmentID{}
			}
			due.add(env, r.ID)
			if found++; found == limit {
				return nil
			}
		}
		if len(rows) < limit {
			return nil
		}
		sc.after = uuid.NullUUID{UUID: rows[len(rows)-1].ID, Valid: true}
	}
}

// turns holds groups by their environment, in the order the environments were first added.
type turns struct {
	order  []entity.ExecutionEnvironmentID
	groups map[entity.ExecutionEnvironmentID][]uuid.UUID
}

func (t *turns) add(env entity.ExecutionEnvironmentID, id uuid.UUID) {
	if t.groups == nil {
		t.groups = map[entity.ExecutionEnvironmentID][]uuid.UUID{}
	}
	if _, ok := t.groups[env]; !ok {
		t.order = append(t.order, env)
	}
	t.groups[env] = append(t.groups[env], id)
}

// take returns at most limit groups, one of each environment in turn.
func (t *turns) take(limit int) []uuid.UUID {
	var out []uuid.UUID
	for i, left := 0, true; left && len(out) < limit; i++ {
		left = false
		for _, env := range t.order {
			if of := t.groups[env]; i < len(of) && len(out) < limit {
				out = append(out, of[i])
				left = true
			}
		}
	}
	return out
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
	environments, _ := s.environments()
	return s.q.EnvironmentGroups(ctx, db, sqlgen.EnvironmentGroupsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind, Environments: environments.placing,
		FromState: string(from), Built: environments.built, JudgedCodes: deployment.JudgedGroupCodes(), Ids: sc.ids, After: sc.after, Environment: sc.environment, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// wantedGroup is what a group is to be applied with, and its mark.
type wantedGroup struct {
	apply  deployment.AppliedGroup
	record deployment.EnvironmentGroupRecord
	// turning is record.Turning.
	turning bool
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
		Filling: !r.IsPrimary && !r.CurrentRevisionID.Valid,
	}.Number()
	steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, number)
	if err != nil {
		return none, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	target := r.TargetRevisionID
	if !target.Valid {
		target = r.CurrentRevisionID
	}
	revision := entity.NewFieldID[deploymententity.RevisionKind](target.UUID)
	approved := number
	// The surge runs only while replicas are replaced.
	turning := record.Turning(s.applyCallTimeout)
	if number > 0 && record.Replaces(deployment.Replacing{Target: revision, Current: currentOf(r), Others: r.Others, Turning: turning}) {
		approved += steps.MaxSurge
	}
	return wantedGroup{record: record, turning: turning, apply: deployment.AppliedGroup{
		Target: revision, Replicas: number, Approved: approved,
		MaxSurge: steps.MaxSurge, MaxUnavailable: steps.MaxUnavailable, Dependencies: r.Dependencies, At: now,
	}.WithinApproval()}, nil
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
	if record.EnvironmentID.IsZero() {
		return entity.NewID[entity.ExecutionEnvironmentKind](r.EnvironmentID), nil
	}
	return record.EnvironmentID, nil
}

// planned is one group of an apply: what to apply, why it is not applied, or both.
type planned struct {
	apply   deployment.GroupApply
	refusal *rejection
	wakes   []entity.Type
}

// PlanApplies makes the content of the replica groups of ids in from and marks them as run by
// their environment. A group that is refused or has to wait gets a failure row, and one of an
// environment in leftOut is only held. An applied group whose increase the usage limits refuse,
// or whose content cannot be made, is applied too with what it may hold. The caller applies the
// rest outside a transaction.
func (s *Store) PlanApplies(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID, leftOut []entity.ExecutionEnvironmentID) (deployment.GroupApplies, error) {
	var out deployment.GroupApplies
	var wakes []entity.Type
	if _, loaded := s.environments(); !loaded || s.collab.Contents == nil {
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
		// deferred is read with the backoff the candidates are chosen with.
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
			if notStarted(r) {
				id := groupIDs([]uuid.UUID{r.ID})[0]
				out.Refused = append(out.Refused, id)
				c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseApply},
					deployment.CodeGroupUnreached, "no connection to the execution environment could be made"))
				continue
			}
			p, err := s.planApply(ctx, tx, r, now.Time)
			if err != nil {
				return err
			}
			wakes = append(wakes, p.wakes...)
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
	s.notify(wakes...)
	return out, nil
}

// planApply plans one group; the zero plan is a group with nothing to apply.
func (s *Store) planApply(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, now time.Time) (out planned, err error) {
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
	var wakes []entity.Type
	defer func() { out.wakes = wakes }()
	made, err := s.groupSpec(ctx, tx, r, next.Apply)
	wakes = append(wakes, made.wakes...)
	switch {
	case err != nil:
		return none, err
	case made.refusal != nil && next.Held:
		// The revision the limits keep running cannot be made. Its reason is not written, so that
		// the count of the refusals of the limits goes on.
		return s.planNumber(ctx, tx, r, contentHeld{wanted: w})
	case made.refusal != nil:
		appendFailure(made.refusal, record.HeldFailure)
		return s.planNumber(ctx, tx, r, contentHeld{wanted: w, refusal: made.refusal})
	}
	// refusal is the refusal of the usage limits of this plan.
	var refusal *rejection
	if !next.Held {
		a := approvalOf(r, record, next.Apply, made.spec)
		if refusal, err = s.approve(ctx, tx, r, a); err != nil {
			return none, err
		}
		if refusal == nil {
			keepApproval(&record, a)
		} else {
			held, ok, err := limited(r, w)
			if err != nil || !ok {
				return planned{refusal: refusal}, err
			}
			appendFailure(refusal, record.HeldFailure)
			back, ok, err := deployment.PlanRevert(heldGroup(r, w), held)
			if err != nil {
				return none, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
			}
			if ok {
				judgement, err := s.judgedWithin(ctx, tx, r, heldJudge{record: &record, next: back})
				made = judgement.made
				wakes = append(wakes, made.wakes...)
				if err != nil {
					return none, err
				}
				if made.refusal == nil {
					next = judgement.next
					next.Rejudge = false
				}
			}
			if !next.Held {
				next = held
				made, err = s.groupSpec(ctx, tx, r, next.Apply)
				wakes = append(wakes, made.wakes...)
				if err != nil {
					return none, err
				}
				if made.refusal != nil {
					// Both reasons are kept, and the number does not go up.
					refusal.message += "; " + made.refusal.message
					return s.planNumber(ctx, tx, r, contentHeld{wanted: w, refusal: refusal})
				}
			}
		}
	}
	if next.Rejudge {
		again, err := s.judgedWithin(ctx, tx, r, heldJudge{record: &record, next: next})
		wakes = append(wakes, again.made.wakes...)
		if err != nil || again.made.refusal != nil {
			return planned{refusal: refusal}, err
		}
		made, next = again.made, again.next
	} else if next.Held {
		if err := s.lowerApproval(ctx, tx, r, heldJudge{record: &record, next: next}); err != nil {
			return none, err
		}
	}
	if next.Postponed && refusal == nil {
		refusal = &rejection{code: deployment.CodeGroupReplacing, message: "the new revision waits until the sessions are replaced, as the deployment allows no surge"}
	}
	// A refused plan with nothing new to send calls nothing, so that a failure of the call does
	// not end the count of the refusals.
	if refusal != nil {
		due, err := s.dueSent(r, record, next)
		if err != nil {
			return none, err
		}
		if !due {
			return planned{refusal: refusal}, s.keepMark(ctx, tx, groupIDs([]uuid.UUID{r.ID})[0], groupMark{record: record, at: now})
		}
	}
	apply, err := s.markApplying(ctx, tx, r, applying{record: record, next: next.Apply})
	if err != nil {
		return none, err
	}
	apply.Spec, apply.Held = made.spec, next.Held || next.Postponed
	apply.Spec.MaxSurge, apply.Spec.MaxUnavailable = apply.Applied.MaxSurge, apply.Applied.MaxUnavailable
	return planned{apply: apply, refusal: refusal}, nil
}

// contentHeld is a group whose content cannot be made.
type contentHeld struct {
	wanted wantedGroup
	// refusal is the reason to write; nil for none.
	refusal *rejection
}

// planNumber plans a group whose content cannot be made: its failure, and the number alone on
// the revision applied already (deployment.PlanNumber). A number above the approved one is
// judged against the usage limits first.
func (s *Store) planNumber(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, in contentHeld) (planned, error) {
	var none planned
	record, refusal, now := in.wanted.record, in.refusal, in.wanted.apply.At
	group := heldGroup(r, in.wanted)
	plan := deployment.PlanNumber(group, refusal != nil && refusal.code == deployment.CodeGroupWaiting)
	if plan.Raise {
		approved := false
		if memory, ok := record.ApprovedMemory(plan.Apply.Target); ok {
			a := approval{apply: plan.Apply, memory: memory, previous: deployment.ReplacedApproval(deployment.Replacement{
				Current: currentOf(r), Target: plan.Apply.Target, Replicas: plan.Apply.Replicas, Approved: r.ApprovedReplicaCount, Record: record,
			})}
			limit, err := s.approve(ctx, tx, r, a)
			if err != nil {
				return none, err
			}
			if limit == nil {
				keepApproval(&record, a)
				approved = true
			} else {
				refusal.message += "; " + limit.message
			}
		}
		if !approved {
			plan = deployment.PlanNumber(group, false)
		}
	}
	plan, err := group.PlanMoved(plan)
	if err != nil {
		return none, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	next := deployment.HeldApply{Apply: plan.Apply, Held: true}
	if !plan.Raise && (plan.Call || plan.Lower) {
		if err := s.lowerApproval(ctx, tx, r, heldJudge{record: &record, next: next}); err != nil {
			return none, err
		}
	}
	id := groupIDs([]uuid.UUID{r.ID})[0]
	if !plan.Call || s.failedRecently(record, now) {
		if !plan.Call && !plan.Lower {
			return planned{refusal: refusal}, nil
		}
		return planned{refusal: refusal}, s.keepMark(ctx, tx, id, groupMark{record: record, at: now})
	}
	apply, err := s.markApplying(ctx, tx, r, applying{record: record, next: next.Apply})
	if err != nil {
		return none, err
	}
	apply.Spec, apply.Held, apply.NumberOnly = replicagroup.ReplicaGroupSpec{Group: id}, true, true
	return planned{apply: apply, refusal: refusal}, nil
}

// lowerApproval lowers what the group holds to a held number below the approved one, and keeps
// the surge of what stays (deployment.KeptApproval).
func (s *Store) lowerApproval(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, in heldJudge) error {
	next := in.next.Apply
	approved, surge := deployment.KeptApproval(r.ApprovedReplicaCount, next)
	if approved < r.ApprovedReplicaCount {
		if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: approved, ID: r.ID}); err != nil {
			return fmt.Errorf("lower the approved number of the replica group %s: %w", r.ID, err)
		}
	}
	in.record.ApprovedSurge = surge
	in.record.Previous = deployment.LowerPrevious(in.record.Previous, next.Replicas)
	return nil
}

// applying is a group about to be applied: its mark and what it is applied with.
type applying struct {
	record deployment.EnvironmentGroupRecord
	next   deployment.AppliedGroup
}

// markApplying marks the group as about to be applied, and returns the apply to make.
func (s *Store) markApplying(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, in applying) (deployment.GroupApply, error) {
	var none deployment.GroupApply
	id := groupIDs([]uuid.UUID{r.ID})[0]
	env, err := s.environmentOf(r)
	if err != nil {
		return none, err
	}
	sent, err := environmentSteps(r, in.record, in.next)
	if err != nil {
		return none, err
	}
	same := in.record.Holds(sent)
	record, withdrawable := in.record.Begin(deployment.BegunApply{
		Environment: env, Apply: sent, Current: currentOf(r), HasSessions: r.HasSessionReplicas, WithdrawWait: s.withdrawWait,
	})
	state, err := s.applyState(ctx, tx, id, same)
	if err != nil {
		return none, err
	}
	if err := s.mark(ctx, tx, id, groupMark{state: state, record: record, at: sent.At}); err != nil {
		return none, err
	}
	return deployment.GroupApply{EnvironmentID: env, Applied: sent, Withdrawable: withdrawable, PlannedAt: sent.At}, nil
}

// keepApproval keeps in the mark what an approval was judged with.
func keepApproval(record *deployment.EnvironmentGroupRecord, a approval) {
	record.ApprovedRevision, record.ApprovedDeviceMemory, record.ApprovedSurge = &a.apply.Target, a.memory, a.surge()
	record.Previous = a.previous
}

// heldJudge is a held apply to judge and the record an approval is kept in.
type heldJudge struct {
	record *deployment.EnvironmentGroupRecord
	next   deployment.HeldApply
}

// judged makes the content of a held apply and judges it; the refusal of the result is that of
// the content or of the usage limits. An approval is stored and kept in record.
func (s *Store) judged(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, in heldJudge) (groupResult, error) {
	made, err := s.groupSpec(ctx, tx, r, in.next.Apply)
	if err != nil || made.refusal != nil {
		return made, err
	}
	a := approvalOf(r, *in.record, in.next.Apply, made.spec)
	if made.refusal, err = s.approve(ctx, tx, r, a); err != nil || made.refusal != nil {
		return made, err
	}
	keepApproval(in.record, a)
	return made, nil
}

// heldResult is what the judgement of a held apply gave, and the apply it judged last.
type heldResult struct {
	made groupResult
	next deployment.HeldApply
}

// judgedWithin is judged, once more without the surge when the usage limits refuse it with one.
func (s *Store) judgedWithin(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, in heldJudge) (heldResult, error) {
	out := heldResult{next: in.next}
	made, err := s.judged(ctx, tx, r, in)
	out.made = made
	if err != nil || made.refusal == nil || made.refusal.code != deployment.CodeGroupLimit || in.next.Apply.Approved <= in.next.Apply.Replicas {
		return out, err
	}
	out.next = in.next.WithoutSurge()
	out.made, err = s.judged(ctx, tx, r, heldJudge{record: in.record, next: out.next})
	out.made.wakes = append(made.wakes, out.made.wakes...)
	return out, err
}

// appendFailure adds the failure of the last held call to the message of a refusal.
func appendFailure(refusal *rejection, failed *deployment.HeldFailure) {
	if failed != nil {
		refusal.message += fmt.Sprintf("; the last call with the approved number failed: %s: %s", failed.Code, failed.Message)
	}
}

// keepMark writes the record of a marked group and keeps the state of its mark.
func (s *Store) keepMark(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, m groupMark) error {
	object, err := s.objects.Get(ctx, tx, groupKey(id))
	if err != nil {
		return fmt.Errorf("read the mark of the replica group %s: %w", id, err)
	}
	m.state = object.ObservedState
	return s.mark(ctx, tx, id, m)
}

// groupResult is the content of a group, or why it is not applied.
type groupResult struct {
	spec    replicagroup.ReplicaGroupSpec
	refusal *rejection
	wakes   []entity.Type
}

// groupSpec makes the content a group is applied with: the target of want, and the current
// revision while it differs. A current revision that cannot be made is left out: the runtime
// keeps the objects of a revision its replicas use.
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
		if err != nil {
			return groupResult{}, err
		}
		out.wakes = append(out.wakes, made.wakes...)
		switch {
		case made.refusal == nil:
			out.spec.Revisions = append(out.spec.Revisions, made.spec)
		case revision == want.Target.UUID():
			return groupResult{refusal: made.refusal, wakes: out.wakes}, nil
		default:
			slog.WarnContext(ctx, "leave an earlier revision out of the apply of a replica group", "replica_group", out.spec.Group,
				"revision", revision, "code", made.refusal.code, "reason", made.refusal.message)
		}
	}
	return out, nil
}

// revisionResult is the content of one revision of a group, or why it is not applied.
type revisionResult struct {
	spec    replicagroup.RevisionSpec
	refusal *rejection
	wakes   []entity.Type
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
		out := refuse(cmp.Or(made.Code, deployment.CodeGroupWaiting), made.Waiting)
		out.wakes = made.Wakes
		return out, nil
	}
	return revisionResult{wakes: made.Wakes, spec: replicagroup.RevisionSpec{
		Revision: entity.NewFieldID[deploymententity.RevisionKind](revision), Container: made.Spec,
		Cluster: replicagroup.ReplicaCluster{Size: in.ClusterSize, SingleNode: in.ClusterMode == "single-node"},
		Drain:   made.Drain,
		Metrics: in.Metrics,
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
				// The group left from while it was deleted from its environment.
				if res.Withdrawn {
					if _, err := s.q.LockGroup(ctx, tx, id.UUID()); err != nil {
						return fmt.Errorf("lock the replica group %s: %w", id, err)
					}
					if err := s.markLost(ctx, tx, id, now.Time); err != nil {
						return err
					}
				}
				continue
			}
			if res.Code != "" {
				if res.Apply.Held {
					// A failure row of a held apply would end the count of the refusals.
					if err := s.markHeldFailure(ctx, tx, id, deployment.HeldFailure{At: now.Time, Code: res.Code, Message: res.Message}); err != nil {
						return err
					}
				} else {
					c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseApply}, res.Code, res.Message))
				}
				withdrawable, err := s.unchanged(ctx, tx, res.Apply)
				if err != nil {
					return err
				}
				switch {
				case !res.Withdrawn:
				case withdrawable:
					if err := s.withdraw(ctx, tx, id); err != nil {
						return err
					}
				default:
					// A later call began before the deletion, which may have taken away what it made.
					if err := s.markLost(ctx, tx, id, now.Time); err != nil {
						return err
					}
				}
				continue
			}
			record, marked, err := s.markOf(ctx, tx, id)
			if err != nil {
				return err
			}
			if !marked {
				continue
			}
			record = record.Accept(res.Apply.Applied, now.Time)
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

// markLost keeps in the mark that what the environment holds of the group may be gone.
func (s *Store) markLost(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, now time.Time) error {
	record, marked, err := s.markOf(ctx, tx, id)
	if err != nil || !marked {
		return err
	}
	return s.keepMark(ctx, tx, id, groupMark{record: record.Lost(now), at: now})
}

// markHeldFailure keeps in the mark the failure of the call of a held apply.
func (s *Store) markHeldFailure(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID, failed deployment.HeldFailure) error {
	record, marked, err := s.markOf(ctx, tx, id)
	if err != nil || !marked {
		return err
	}
	record.HeldFailure = &failed
	return s.keepMark(ctx, tx, id, groupMark{record: record, at: failed.At})
}

// DueGroupDeletions returns at most limit marked groups that ended, or have no revision to run,
// and whose environment has a deletion to do: the first one, or the confirmation once wait passed
// since it and since the last apply. It removes the marks of deleted execution environments.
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
		out = append(out, deployment.DueGroupDeletion{
			ID: groupIDs([]uuid.UUID{r.ID})[0], EnvironmentID: record.EnvironmentID, Confirm: record.DeleteRequestedAt != nil,
			ApplyingAt: record.ApplyingAt, DeleteRequestedAt: record.DeleteRequestedAt,
		})
	}
	return out, nil
}

// GroupDeletionDue reports whether the deletion of due is still to ask: its group still ended or
// has no revision to run, and its mark did not change since due was read.
func (s *Store) GroupDeletionDue(ctx context.Context, due deployment.DueGroupDeletion) (bool, error) {
	observed, found, err := db.Optional(s.q.EndedEnvironmentGroupMark(ctx, s.pool, sqlgen.EndedEnvironmentGroupMarkParams{
		GroupKind: deployment.EnvironmentGroupObjectKind, ExternalID: due.ID.String()}))
	if err != nil {
		return false, fmt.Errorf("read the mark of the replica group %s: %w", due.ID, err)
	}
	if !found {
		return false, nil
	}
	var record deployment.EnvironmentGroupRecord
	if err := json.Unmarshal(observed, &record); err != nil {
		return false, fmt.Errorf("read the mark of the replica group %s: %w", due.ID, err)
	}
	return due.Unchanged(record), nil
}

// RecordGroupDeletion records one pass over an ended group, under the lock of the group.
// GroupDeletionGone removes the mark when it did not change since due was read. Otherwise the
// time of the first accepted deletion is kept and the group is taken again after the others. An
// accepted deletion of a group an apply began for since due was read may have taken it away, so
// that apply counts as unrecorded and the group is applied again.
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
		if result == deployment.GroupDeletionGone && due.Unchanged(record) {
			// No one asks about the group without its mark, so its replicas end with it.
			if err := s.endRuntimeReplicas(ctx, tx, id); err != nil {
				return err
			}
			// A group with no revision left holds nothing once its environment has none of it.
			if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: 0, ID: id.UUID()}); err != nil {
				return fmt.Errorf("drop the approved number of the replica group %s: %w", id, err)
			}
			return s.objects.Delete(ctx, tx, groupKey(id))
		}
		if result == deployment.GroupDeletionSkipped {
			// The mark only goes behind the others.
			now, err := s.q.DatabaseClock(ctx, tx)
			if err != nil {
				return fmt.Errorf("read the database clock: %w", err)
			}
			return s.keepMark(ctx, tx, id, groupMark{record: record, at: now.Time})
		}
		now, err := s.q.DatabaseClock(ctx, tx)
		if err != nil {
			return fmt.Errorf("read the database clock: %w", err)
		}
		kept, state := due.Kept(record, result, now.Time)
		return s.mark(ctx, tx, id, groupMark{state: state, record: kept, at: now.Time})
	})
	if err != nil {
		return fmt.Errorf("record the deletion of the replica group %s: %w", id, err)
	}
	s.notify(groupType())
	return nil
}

// withdraw takes back the mark of a group its environment rejected before it accepted it, so
// that its sessions are scaled again. The mark and the approval end together.
func (s *Store) withdraw(ctx context.Context, tx pgx.Tx, id deployment.ReplicaGroupID) error {
	if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: 0, ID: id.UUID()}); err != nil {
		return fmt.Errorf("drop the approved number of the replica group %s: %w", id, err)
	}
	if err := s.endRuntimeReplicas(ctx, tx, id); err != nil {
		return err
	}
	if err := s.objects.Delete(ctx, tx, groupKey(id)); err != nil {
		return fmt.Errorf("unmark the replica group %s: %w", id, err)
	}
	return nil
}

// unchanged reports whether the group of apply is still as its apply was planned: not accepted
// and with no later call.
func (s *Store) unchanged(ctx context.Context, tx pgx.Tx, apply deployment.GroupApply) (bool, error) {
	record, marked, err := s.markOf(ctx, tx, apply.Spec.Group)
	if err != nil {
		return false, err
	}
	return marked && record.Unaccepted(apply.PlannedAt), nil
}

// Withdrawable reports whether the group of apply may still be deleted from its environment.
func (s *Store) Withdrawable(ctx context.Context, apply deployment.GroupApply) (bool, error) {
	var out bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = s.unchanged(ctx, tx, apply)
		return err
	})
	return out, err
}
