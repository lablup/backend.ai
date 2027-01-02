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
		Current: currentOf(r), Strategy: r.Strategy, Settings: r.StrategySettings,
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
// judgement, and after another judgement the asked number when it is a decrease.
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
		return deployment.HeldApply{Apply: w.apply}, w.record.Applied.Rescales(w.apply, false), nil
	}
	held, ok, err := limited(r, w)
	return held, ok && !held.Rejudge, err
}

// asked returns what the next apply of a group uses before the usage limits are judged, false
// when there is nothing to apply. While the group is deferred the request is not judged again: a
// revert approved already goes on, and else after the usage limits the approved number of the
// applied revision, after another judgement a decrease of it.
func (s *Store) asked(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (deployment.HeldApply, bool, error) {
	out := deployment.HeldApply{Apply: w.apply}
	if r.Deferred {
		held, ok, err := deferred(r, w)
		if err != nil {
			return deployment.HeldApply{}, false, err
		}
		if !ok {
			return deployment.HeldApply{}, false, nil
		}
		out = held
	}
	// A failed call of a decrease waits the recheck, as that of a held apply does.
	waits := deployment.HeldApply{Apply: out.Apply, Held: out.Held || r.Deferred}
	return out, s.due(w.record, waits, w.apply.At), nil
}

// due reports whether the apply of next has to be called now. A held apply whose call failed
// waits the recheck.
func (s *Store) due(record deployment.EnvironmentGroupRecord, next deployment.HeldApply, now time.Time) bool {
	if next.Held && record.HeldFailure != nil && now.Sub(record.HeldFailure.At) < s.applyRecheck {
		return false
	}
	return record.Applied.Due(next.Apply, s.applyRecheck)
}
