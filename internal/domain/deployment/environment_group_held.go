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
	// ApprovedSurge is the part of Approved that is the surge of a replacement.
	ApprovedSurge int32
	// Failed is set when the last call of a held apply failed.
	Failed bool
	// Others is set while a replica of another revision than the wanted target is reported.
	Others bool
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
	// A way back the environment took replaces replicas while those of the other one are reported.
	replacing := in.Current != nil && *in.Current != applied.Target || applied.Target == in.Wanted.Target && in.Others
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
	out.Apply = want.WithinApproval()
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
	out.Apply = out.Apply.WithinApproval()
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
	// The surge approved with the revert stays; one approved without a surge runs none.
	want.Replicas, want.Approved = number, min(in.Approved, number+steps.MaxSurge)
	want.MaxSurge, want.MaxUnavailable = steps.MaxSurge, steps.MaxUnavailable
	return HeldApply{Apply: want.WithinApproval(), Held: true}, true, nil
}

// NumberPlan is what is done with the number of a group whose content cannot be made.
type NumberPlan struct {
	// Apply is the content applied already with the number to hold.
	Apply AppliedGroup
	// Call is set when the number is sent to the environment.
	Call bool
	// Raise is set when the number is above the approved one and has to be judged before.
	Raise bool
	// Lower is set when the approval goes down with no call.
	Lower bool
}

// PlanNumber plans the number of a group whose content cannot be made, on the revision applied
// already; the zero plan for a group never applied. waiting is set while the content only waits
// and no rule refuses it: a number above the approved one is then asked for. Otherwise the number
// does not pass the approved one. While the target is another revision, it does not pass the
// applied one either, unless the approval is of the applied revision. The
// number of the applied revision is sent again when more was approved or the last call failed, also
// while the target is another revision when that approval is of the applied one.
func PlanNumber(in HeldGroup, waiting bool) NumberPlan {
	applied := in.Applied
	if applied == nil {
		return NumberPlan{}
	}
	// With no approval kept the applied number stands. An approval of another revision says how
	// low the applied one went alone.
	own := in.ApprovedRevision != nil && *in.ApprovedRevision == applied.Target
	approved := applied.Replicas
	switch {
	case own:
		approved = max(in.Approved-in.ApprovedSurge, 0)
	case in.ApprovedRevision != nil:
		approved = min(max(in.Approved-in.ApprovedSurge, 0), applied.Replicas)
	}
	same := in.Wanted.Target == applied.Target
	raise := same && waiting && in.Wanted.Replicas > approved
	number := in.Wanted.Replicas
	if !raise {
		number = min(number, approved)
	}
	if !same && !own {
		number = min(number, applied.Replicas)
	}
	out := *applied
	out.Replicas, out.Approved, out.At = number, number, in.Wanted.At
	replacing := in.Current != nil && *in.Current != applied.Target || same && in.Others
	if replacing && number > 0 {
		out.Approved += out.MaxSurge
	}
	plan := NumberPlan{Apply: out.WithinApproval(), Raise: raise}
	plan.Call = raise || number != applied.Replicas || (same || own) && (approved > number || in.Failed)
	// The surge of a replacement that ended is not held any more.
	plan.Lower = !plan.Call && same && own && !replacing && out.Approved < in.Approved
	return plan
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

// KeptApproval returns the approved number and its surge that stay when next is held with no
// new judgement, from the stored approved number. It does not go up, and the surge is what it
// holds beside the replicas, also when the sum stays and the replicas went down.
func KeptApproval(stored int32, next AppliedGroup) (approved, surge int32) {
	approved = min(next.Approved, stored)
	return approved, max(approved-next.Replicas, 0)
}
