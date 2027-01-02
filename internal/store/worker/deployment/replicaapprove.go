package workerdeployment

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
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
	out.previous = lowered(previousOf(r, record, apply.Target), apply.Replicas)
	return out
}

// previousOf is what is held of the current revision while target replaces it, nil when it does
// not. A current revision approved last holds the stored number without its surge; after
// another replacement of the same current revision, what was kept then.
func previousOf(r sqlgen.EnvironmentGroupsRow, record deployment.EnvironmentGroupRecord, target deploymententity.RevisionID) *deployment.PreviousApproval {
	current := r.CurrentRevisionID
	if !current.Valid || current.UUID == target.UUID() {
		return nil
	}
	if record.ApprovedRevision != nil && record.ApprovedRevision.UUID() == current.UUID {
		return &deployment.PreviousApproval{
			Revision: *record.ApprovedRevision, Replicas: max(r.ApprovedReplicaCount-record.ApprovedSurge, 0),
			DeviceMemory: record.ApprovedDeviceMemory,
		}
	}
	if record.Previous != nil && record.Previous.Revision.UUID() == current.UUID {
		return record.Previous
	}
	return nil
}

// lowered is previous with at most replicas: a decrease during a replacement lowers what is
// kept of the replaced revision too.
func lowered(previous *deployment.PreviousApproval, replicas int32) *deployment.PreviousApproval {
	if previous == nil || previous.Replicas <= replicas {
		return previous
	}
	out := *previous
	out.Replicas = replicas
	return &out
}

// effective is what a group is to be applied with while the usage limits decide the number.
type effective struct {
	apply deployment.AppliedGroup
	// held is set when the group keeps the applied revision and an approved number instead of
	// what it asks for.
	held bool
	// rejudge is set when the approved number is of another revision than the applied one, so
	// that the applied one has to be judged before it is applied.
	rejudge bool
}

// limited returns the apply of a group whose increase was refused, false for a group that is
// not applied: only a revision applied already runs on, with its approved number. A refused
// increase never lowers the number the environment runs.
func limited(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	applied := w.record.Applied
	if applied == nil || r.ApprovedReplicaCount < 1 {
		return effective{}, false, nil
	}
	out := effective{held: true}
	stored := r.ApprovedReplicaCount
	if w.record.ApprovedRevision == nil || *w.record.ApprovedRevision != applied.Target {
		out.rejudge, stored = true, applied.Approved
	}
	if stored < 1 {
		return effective{}, false, nil
	}
	want := w.apply
	want.Target = applied.Target
	replacing := r.CurrentRevisionID.Valid && r.CurrentRevisionID.UUID != applied.Target.UUID()
	kept, err := heldSteps(r, *applied, heldBounds{asked: want.Replicas, stored: stored, replacing: replacing})
	if err != nil {
		return effective{}, false, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	number, steps := kept.number, kept.steps
	want.Replicas, want.Approved = number, number
	if replacing {
		// The surge stays within the approved number.
		if steps.MaxSurge > stored-number {
			steps.MaxSurge = max(stored-number, 0)
			if steps.MaxSurge == 0 && steps.MaxUnavailable == 0 {
				steps.MaxUnavailable = 1
			}
		}
		want.Approved += steps.MaxSurge
	}
	want.MaxSurge, want.MaxUnavailable = steps.MaxSurge, steps.MaxUnavailable
	out.apply = want
	return out, true, nil
}

// heldBounds are what limits the number of a held apply.
type heldBounds struct {
	asked, stored int32
	replacing     bool
}

// heldNumber is the number and the steps of a held apply.
type heldNumber struct {
	number int32
	steps  deployment.GroupSteps
}

// heldSteps is the number and the steps of a held apply of at most the asked replicas. The
// applied ones stay for an increase, unless a bigger number was approved and its call did not
// record an answer. A stored number below the applied one is an approved decrease: then, and for
// a decrease, it is the largest number that fits stored with its surge.
func heldSteps(r sqlgen.EnvironmentGroupsRow, applied deployment.AppliedGroup, in heldBounds) (heldNumber, error) {
	stay := heldNumber{number: applied.Replicas, steps: deployment.GroupSteps{MaxSurge: applied.MaxSurge, MaxUnavailable: applied.MaxUnavailable}}
	increase := applied.Approved <= in.stored && in.asked >= applied.Replicas
	if increase && applied.Approved == in.stored {
		return stay, nil
	}
	fit, err := fitting(r, in)
	if increase && fit.number <= applied.Replicas {
		return stay, err
	}
	return fit, err
}

// fitting is the largest number of at most the asked replicas that stays within stored with its
// surge.
func fitting(r sqlgen.EnvironmentGroupsRow, in heldBounds) (heldNumber, error) {
	for number := min(in.asked, in.stored); ; number-- {
		steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, number)
		if err != nil || !in.replacing || number <= 1 || number+steps.MaxSurge <= in.stored {
			return heldNumber{number: number, steps: steps}, err
		}
	}
}

// reverted is the held apply of a group whose refused request goes back to its current revision:
// the kept number with that revision, which is judged before it is applied. false for any other
// request.
func reverted(r sqlgen.EnvironmentGroupsRow, w wantedGroup, held effective) (effective, bool) {
	current := r.CurrentRevisionID
	if !current.Valid || current.UUID != w.apply.Target.UUID() || held.apply.Target == w.apply.Target {
		return effective{}, false
	}
	out := held
	out.apply.Target, out.apply.Approved, out.rejudge = w.apply.Target, held.apply.Replicas, true
	return out, true
}

// asked returns what the next apply of a group uses before the usage limits are judged, false
// when there is nothing to apply. While the backoff of a refusal lasts and the deployment did not
// change, the request is not judged again, nor is another revision than the applied one.
func (s *Store) asked(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	out := effective{apply: w.apply}
	if r.LimitDeferred {
		held, ok, err := limited(r, w)
		if err != nil || !ok || held.rejudge {
			return effective{}, false, err
		}
		out = held
	}
	return out, s.due(w.record, out, w.apply.At), nil
}

// due reports whether the apply of next has to be called now. A held apply whose call failed
// waits the recheck.
func (s *Store) due(record deployment.EnvironmentGroupRecord, next effective, now time.Time) bool {
	if next.held && record.HeldFailure != nil && now.Sub(record.HeldFailure.At) < s.applyRecheck {
		return false
	}
	return record.Applied.Due(next.apply, s.applyRecheck)
}
