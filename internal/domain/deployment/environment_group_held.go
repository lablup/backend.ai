package deployment

import (
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
)

// HeldApply is what a group is to be applied with while the usage limits decide the number.
type HeldApply struct {
	Apply AppliedGroup
	// Held is set when the group keeps an approved number instead of what it asks for.
	Held bool
	// Rejudge is set when the revision to apply has to be judged before it is applied.
	Rejudge bool
}

// HeldGroup is what the apply of a group under a refusal is computed from.
type HeldGroup struct {
	// Wanted is what the group asks for.
	Wanted AppliedGroup
	// Applied is what the environment accepted last; nil before.
	Applied *AppliedGroup
	// ApprovedRevision and Approved are the revision and the number approved last.
	ApprovedRevision *deploymententity.RevisionID
	Approved         int32
	// Current is the current revision of the group; nil for none.
	Current  *deploymententity.RevisionID
	Strategy string
	Settings []byte
}

// PlanHeld returns the apply of a group whose increase was refused, false for a group that is
// not applied: only a revision applied already runs on, with its approved number. A refused
// increase never lowers the number the environment runs.
func PlanHeld(in HeldGroup) (HeldApply, bool, error) {
	applied := in.Applied
	if applied == nil || in.Approved < 1 {
		return HeldApply{}, false, nil
	}
	out := HeldApply{Held: true}
	stored := in.Approved
	if in.ApprovedRevision == nil || *in.ApprovedRevision != applied.Target {
		out.Rejudge, stored = true, applied.Approved
	}
	if stored < 1 {
		return HeldApply{}, false, nil
	}
	want := in.Wanted
	want.Target = applied.Target
	replacing := in.Current != nil && *in.Current != applied.Target
	kept, err := keptNumber(in, keptBounds{asked: want.Replicas, stored: stored, replacing: replacing})
	if err != nil {
		return HeldApply{}, false, err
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
	out.Apply = want
	return out, true, nil
}

// PlanRevert returns the apply of a group whose refused request goes back to its current
// revision: the number held keeps with that revision, which is judged before it is applied.
// false for any other request.
func PlanRevert(in HeldGroup, held HeldApply) (HeldApply, bool) {
	if in.Current == nil || *in.Current != in.Wanted.Target || held.Apply.Target == in.Wanted.Target {
		return HeldApply{}, false
	}
	out := held
	out.Apply.Target, out.Apply.Approved, out.Rejudge = in.Wanted.Target, held.Apply.Replicas, true
	return out, true
}

// PlanResumedRevert returns the apply of a revert approved under a refusal that the environment
// did not accept yet: the current revision with the approved number, with no new judgement.
// false for any other group.
func PlanResumedRevert(in HeldGroup) (HeldApply, bool, error) {
	target := in.Wanted.Target
	if in.Applied == nil || in.Applied.Target == target || in.Approved < 1 ||
		in.ApprovedRevision == nil || *in.ApprovedRevision != target || in.Current == nil || *in.Current != target {
		return HeldApply{}, false, nil
	}
	number := min(in.Wanted.Replicas, in.Approved)
	steps, err := StepsOf(in.Strategy, in.Settings, number)
	if err != nil {
		return HeldApply{}, false, err
	}
	want := in.Wanted
	want.Replicas, want.Approved = number, number
	want.MaxSurge, want.MaxUnavailable = steps.MaxSurge, steps.MaxUnavailable
	return HeldApply{Apply: want, Held: true}, true, nil
}

// PlanNumber returns the apply of a group whose content cannot be made: the number asked for
// alone, on the content applied already (AppliedGroup.Rescales). false when the number stays.
// While the group replaces a revision, the surge of the applied content is approved with the
// number. An increase is still to be judged against the usage limits.
func PlanNumber(in HeldGroup, waiting bool) (HeldApply, bool) {
	if !in.Applied.Rescales(in.Wanted, waiting) {
		return HeldApply{}, false
	}
	out := *in.Applied
	out.Replicas, out.Approved, out.At = in.Wanted.Replicas, in.Wanted.Replicas, in.Wanted.At
	if in.Current != nil && *in.Current != out.Target && out.Replicas > 0 {
		out.Approved += out.MaxSurge
	}
	return HeldApply{Apply: out, Held: true}, true
}

// keptBounds are what limits the number of a held apply.
type keptBounds struct {
	asked, stored int32
	replacing     bool
}

// keptSteps are the number and the steps of a held apply.
type keptSteps struct {
	number int32
	steps  GroupSteps
}

// keptNumber is the number and the steps of a held apply of at most the asked replicas. The
// applied ones stay for an increase, unless a bigger number was approved and its call did not
// record an answer. A stored number below the applied one is an approved decrease: then, and for
// a decrease, it is the largest number that fits stored with its surge.
func keptNumber(in HeldGroup, bounds keptBounds) (keptSteps, error) {
	applied := in.Applied
	stay := keptSteps{number: applied.Replicas, steps: GroupSteps{MaxSurge: applied.MaxSurge, MaxUnavailable: applied.MaxUnavailable}}
	increase := applied.Approved <= bounds.stored && bounds.asked >= applied.Replicas
	if increase && applied.Approved == bounds.stored {
		return stay, nil
	}
	fit, err := fittingNumber(in, bounds)
	if increase && fit.number <= applied.Replicas {
		return stay, err
	}
	return fit, err
}

// fittingNumber is the largest number of at most the asked replicas that stays within stored
// with its surge.
func fittingNumber(in HeldGroup, bounds keptBounds) (keptSteps, error) {
	for number := min(bounds.asked, bounds.stored); ; number-- {
		steps, err := StepsOf(in.Strategy, in.Settings, number)
		if err != nil || !bounds.replacing || number <= 1 || number+steps.MaxSurge <= bounds.stored {
			return keptSteps{number: number, steps: steps}, err
		}
	}
}

// Replacement is an approval that may replace the current revision of a group, and what was
// approved before it.
type Replacement struct {
	// Current is the current revision of the group; nil for none.
	Current *deploymententity.RevisionID
	// Target and Replicas are the revision and the number approved now, the surge left out.
	Target   deploymententity.RevisionID
	Replicas int32
	// Approved is the number stored before, and Record the mark kept with it.
	Approved int32
	Record   EnvironmentGroupRecord
}

// ReplacedApproval is what is held of the current revision while the target replaces it, nil
// when it does not, with at most the replicas approved now. A current revision approved last
// holds the stored number without its surge; after another replacement of the same current
// revision, what was kept then.
func ReplacedApproval(in Replacement) *PreviousApproval {
	current, record := in.Current, in.Record
	if current == nil || *current == in.Target {
		return nil
	}
	if record.ApprovedRevision != nil && *record.ApprovedRevision == *current {
		return LowerPrevious(&PreviousApproval{
			Revision: *current, Replicas: max(in.Approved-record.ApprovedSurge, 0), DeviceMemory: record.ApprovedDeviceMemory,
		}, in.Replicas)
	}
	if record.Previous != nil && record.Previous.Revision == *current {
		return LowerPrevious(record.Previous, in.Replicas)
	}
	return nil
}

// LowerPrevious is previous with at most replicas: a decrease during a replacement lowers what
// is kept of the replaced revision too.
func LowerPrevious(previous *PreviousApproval, replicas int32) *PreviousApproval {
	if previous == nil || previous.Replicas <= replicas {
		return previous
	}
	out := *previous
	out.Replicas = replicas
	return &out
}
