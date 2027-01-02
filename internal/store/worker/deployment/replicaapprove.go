package workerdeployment

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// approval is a number to approve.
type approval struct {
	apply deployment.AppliedGroup
	// memory is the memory of one whole device of the revision.
	memory int64
	// previous is what the replacement holds of the current revision; nil for none.
	previous *deployment.PreviousApproval
}

// surge is the part of the approved number that is the surge of a replacement.
func (a approval) surge() int32 { return max(a.apply.Approved-a.apply.Replicas, 0) }

// approve judges the number of the group against the usage limits and stores it. A refusal keeps
// the stored number.
func (s *Store) approve(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, a approval) (*rejection, error) {
	id := groupIDs([]uuid.UUID{r.ID})[0]
	message, err := s.collab.Contents.CheckReplicas(ctx, tx, deployment.ReplicaCheck{
		Group: id, Owner: r.OwnerID, Project: r.ProjectID, Domain: r.DomainID, ResourceGroup: r.ResourceGroupID,
		Target: a.apply.Target, Approved: a.apply.Approved, DeviceMemory: a.memory, Surge: a.surge(), Previous: a.previous,
	})
	if err != nil {
		return nil, fmt.Errorf("check the usage limits of the replica group %s: %w", id, err)
	}
	if message != "" {
		return &rejection{code: deployment.CodeGroupLimit, message: message}, nil
	}
	if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: a.apply.Approved, ID: r.ID}); err != nil {
		return nil, fmt.Errorf("store the approved number of the replica group %s: %w", id, err)
	}
	return nil, nil
}

// approvalOf is the approval of apply with the content spec. The same revision without a bigger
// number keeps the device memory it was approved with, whatever the devices are now.
func approvalOf(r sqlgen.EnvironmentGroupsRow, record deployment.EnvironmentGroupRecord, apply deployment.AppliedGroup, spec replicagroup.ReplicaGroupSpec) approval {
	out := approval{apply: apply}
	// The first revision of a spec is the target.
	if len(spec.Revisions) > 0 && spec.Revisions[0].Container.Devices != nil {
		out.memory = spec.Revisions[0].Container.Devices.MemoryBytes
	}
	same := record.ApprovedRevision != nil && *record.ApprovedRevision == apply.Target
	if same && record.ApprovedDeviceMemory > 0 && apply.Approved <= r.ApprovedReplicaCount {
		out.memory = record.ApprovedDeviceMemory
	}
	out.previous = deployment.ReplacedApproval(deployment.Replacement{
		Current: currentOf(r), Target: apply.Target, Replicas: apply.Replicas, Approved: r.ApprovedReplicaCount, Record: record,
	})
	return out
}

// currentOf is the current revision of the group, nil for none.
func currentOf(r sqlgen.EnvironmentGroupsRow) *deploymententity.RevisionID {
	if !r.CurrentRevisionID.Valid {
		return nil
	}
	current := entity.NewFieldID[deploymententity.RevisionKind](r.CurrentRevisionID.UUID)
	return &current
}

// heldGroup is the row and the wanted values of a group as the held applies are computed from.
func heldGroup(r sqlgen.EnvironmentGroupsRow, w wantedGroup) deployment.HeldGroup {
	return deployment.HeldGroup{
		Wanted: w.apply, Applied: w.record.Applied, ApprovedRevision: w.record.ApprovedRevision, Approved: r.ApprovedReplicaCount,
		ApprovedSurge: w.record.ApprovedSurge, Failed: w.record.HeldFailure != nil,
		Others: r.Others, OthersApplied: r.OthersApplied, Sending: w.record.Sending, Mixed: w.record.Mixed, Turning: w.turning, Current: currentOf(r), Strategy: r.Strategy, Settings: r.StrategySettings,
		Sessions: r.SessionReplicas, Running: w.record.Held(),
	}
}

// limited is deployment.PlanHeld of the group.
func limited(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (deployment.HeldApply, bool, error) {
	held, ok, err := deployment.PlanHeld(heldGroup(r, w))
	if err != nil {
		return held, false, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	return held, ok, nil
}

// deferred is the apply of a group while the backoff of a judgement lasts, false when there is
// none: a revert approved already, else after the usage limits the applied revision with no
// judgement. After another judgement the content is judged again only when the number has to be
// set without it (deployment.PlanNumber).
func deferred(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (deployment.HeldApply, bool, error) {
	resumed, ok, err := deployment.PlanResumedRevert(heldGroup(r, w))
	if err != nil {
		return resumed, false, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	if ok {
		return resumed, true, nil
	}
	if r.FailureCode != deployment.CodeGroupLimit {
		// It is not Held: a content that can be made now is judged and applied whole.
		plan, err := numberPlan(r, w, false)
		return deployment.HeldApply{Apply: w.apply}, plan.Call || plan.Lower, err
	}
	held, ok, err := limited(r, w)
	return held, ok && !held.Rejudge, err
}

// asked returns what the next apply of a group uses before the usage limits are judged, false
// when there is nothing to apply. While the group is deferred the request is not judged again
// (deferred). A postponed revision defers nothing.
func (s *Store) asked(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (deployment.HeldApply, bool, error) {
	var none deployment.HeldApply
	steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, w.apply.Replicas)
	if err != nil {
		return none, false, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	wanted, postponed := deployment.Postponement{
		Surge: steps.MaxSurge, Sessions: r.SessionReplicas, Ready: r.EnvironmentReady, Applied: w.record.Applied, Current: currentOf(r),
	}.Postpone(w.apply)
	w.apply = wanted
	out := deployment.HeldApply{Apply: w.apply}
	if r.Deferred && r.FailureCode != deployment.CodeGroupReplacing {
		held, ok, err := deferred(r, w)
		if err != nil || !ok {
			return none, false, err
		}
		held.Postponed = postponed
		if held.Held {
			due, err := s.dueSent(r, w.record, held)
			return held, due, err
		}
		// A failed call of the number waits the recheck, as that of a held apply does.
		return held, !s.failedRecently(w.record, w.apply.At), nil
	}
	out.Postponed = postponed
	// The number and the approval may have to be set while the content stays the same.
	plan, err := numberPlan(r, w, false)
	if err != nil {
		return none, false, err
	}
	if (plan.Call || plan.Lower) && !s.failedRecently(w.record, w.apply.At) {
		return out, true, nil
	}
	due, err := s.dueSent(r, w.record, out)
	return out, due, err
}

// numberPlan is deployment.PlanNumber of the group of r, with the call the sessions that ended or
// started ask for (deployment.HeldGroup.PlanMoved).
func numberPlan(r sqlgen.EnvironmentGroupsRow, w wantedGroup, waiting bool) (deployment.NumberPlan, error) {
	group := heldGroup(r, w)
	plan, err := group.PlanMoved(deployment.PlanNumber(group, waiting))
	if err != nil {
		return plan, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	return plan, nil
}

// failedRecently reports whether the last held call failed within the recheck.
func (s *Store) failedRecently(record deployment.EnvironmentGroupRecord, now time.Time) bool {
	return record.HeldFailure != nil && now.Sub(record.HeldFailure.At) < s.applyRecheck
}

// environmentSteps is apply as the environment of the group is sent it, with the places the
// sessions not ended take left out.
func environmentSteps(r sqlgen.EnvironmentGroupsRow, record deployment.EnvironmentGroupRecord, apply deployment.AppliedGroup) (deployment.AppliedGroup, error) {
	steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, apply.Replicas)
	if err != nil {
		return apply, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	return deployment.MigrationSteps(apply, deployment.SessionMigration{Sessions: r.SessionReplicas, Running: record.Held(), Steps: steps}), nil
}

// due reports whether the apply of next has to be called now. A held apply whose call failed
// waits the recheck.
func (s *Store) due(record deployment.EnvironmentGroupRecord, next deployment.HeldApply, now time.Time) bool {
	if next.Held && s.failedRecently(record, now) {
		return false
	}
	return record.Due(next.Apply, s.applyRecheck)
}

// dueSent is due of next as the environment of the group of r is sent it.
func (s *Store) dueSent(r sqlgen.EnvironmentGroupsRow, record deployment.EnvironmentGroupRecord, next deployment.HeldApply) (bool, error) {
	sent, err := environmentSteps(r, record, next.Apply)
	if err != nil {
		return false, err
	}
	next.Apply = sent
	return s.due(record, next, sent.At), nil
}
