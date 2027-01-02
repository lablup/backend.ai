package deployment

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// A replica group an execution environment runs (one that places its replicas) is marked with a
// runtime object. The worker applies its content and its number to the environment instead of
// making a session for each replica.
const (
	// EnvironmentGroupObjectKind is the external_kind of the mark; its name is the group id.
	EnvironmentGroupObjectKind = "replica_group_runtime"

	// The observed states of the mark.
	EnvironmentGroupApplying = "applying"
	EnvironmentGroupApplied  = "applied"
	EnvironmentGroupDeleting = "deleting"

	// PhaseApply is the phase of the apply of a replica group to its environment.
	PhaseApply = "apply"

	// CodeGroupDesignatedAgents and CodeGroupCluster refuse a group no environment runs.
	CodeGroupDesignatedAgents = "replica_group_designated_agents"
	CodeGroupCluster          = "replica_group_cluster"
	// CodeGroupRefused is a group the rules of the session creation refuse.
	CodeGroupRefused = "replica_group_refused"
	// CodeGroupWaiting is a revision that needs what is not there yet.
	CodeGroupWaiting = "replica_group_waiting"
	// CodeGroupLimit is a number of replicas the usage limits of the owner, the project or the
	// domain do not allow; the approved number stays.
	CodeGroupLimit = "replica_group_limit"
	// CodeGroupRejected is a call the environment rejected with no code.
	CodeGroupRejected = "replica_group_rejected"
	// CodeGroupUnreached is a call to the environment that failed.
	CodeGroupUnreached = "replica_group_unreached"
	// CodeGroupReplacing is a new revision that waits until the sessions are replaced.
	CodeGroupReplacing = "replica_group_replacing"
)

// EnvironmentGroupRecord is the JSON of the observed column of the mark. It holds no secret.
type EnvironmentGroupRecord struct {
	EnvironmentID entity.ExecutionEnvironmentID `json:"execution_environment_id"`
	// ApplyingAt is when the last call to apply was about to start.
	ApplyingAt time.Time `json:"applying_at"`
	// ApplyingTarget is the revision that call was made with.
	ApplyingTarget *deploymententity.RevisionID `json:"applying_target,omitempty"`
	// Applied is what the environment accepted last; nil before.
	Applied *AppliedGroup `json:"applied,omitempty"`
	// ApprovedRevision is the revision the approved number of the group was last approved with.
	ApprovedRevision *deploymententity.RevisionID `json:"approved_revision_id,omitempty"`
	// ApprovedDeviceMemory is the memory of one whole device the approved revision was judged
	// with; 0 for a revision that asks for none.
	ApprovedDeviceMemory int64 `json:"approved_device_memory,omitempty"`
	// ApprovedSurge is the part of the approved number that is the surge of a replacement.
	ApprovedSurge int32 `json:"approved_surge,omitempty"`
	// Previous is what was approved of the current revision when another one was approved to
	// replace it. It counts while the group still has that current revision.
	Previous *PreviousApproval `json:"previous,omitempty"`
	// HeldFailure is the failure of the last call of a held apply.
	HeldFailure *HeldFailure `json:"held_failure,omitempty"`
	// DeleteRequestedAt is when the first deletion was asked.
	DeleteRequestedAt *time.Time `json:"delete_requested_at,omitempty"`
	// Unanswered is set, while nothing is applied, once a call to apply began whose answer may
	// be missing: the environment may still accept it.
	Unanswered bool `json:"unanswered,omitempty"`
	// Highest is the highest number of replicas of the calls begun since the last acceptance:
	// the environment may run as many.
	Highest *int32 `json:"highest,omitempty"`
	// ShrunkAt is when the number of the environment was last lowered: the replicas it removed
	// may be recorded as ready for a while.
	ShrunkAt *time.Time `json:"shrunk_at,omitempty"`
	// Reported are the runtime ids of the replicas the last report had as ready or unknown. A
	// replica recorded as ready that is not among them ends no session.
	Reported []string `json:"reported,omitempty"`
	// ReportedAt is when the report of Reported was asked: a report asked before it is not kept.
	// It is written with a changed Reported, for the first report of another ReportedBy and for the
	// first report that is past a lowered number.
	ReportedAt *time.Time `json:"reported_at,omitempty"`
	// ReportedBy names the worker process that wrote Reported.
	ReportedBy string `json:"reported_by,omitempty"`
	// Sending is the target of the calls begun since the last acceptance. A target other than the
	// revision of the sessions is kept over one that is it, as the environment may have taken it.
	Sending *deploymententity.RevisionID `json:"sending,omitempty"`
	// Mixed is set while those calls had different revisions: the environment may have taken any
	// of them, so the next acceptance turns the group.
	Mixed bool `json:"mixed,omitempty"`
	// TurnedAt is when a call was accepted while the environment had or may have taken another
	// revision than its target. A call of the same target does not move it.
	TurnedAt *time.Time `json:"turned_at,omitempty"`
	// TurnSeenAt is when a report past TurnedAt whose replicas were all recorded was asked.
	TurnSeenAt *time.Time `json:"turn_seen_at,omitempty"`
}

// AppliedGroup is what a group was applied with.
type AppliedGroup struct {
	Target         deploymententity.RevisionID `json:"target"`
	MaxSurge       int32                       `json:"max_surge"`
	MaxUnavailable int32                       `json:"max_unavailable"`
	// Replicas is the number the environment is scaled to.
	Replicas int32 `json:"replicas"`
	// Approved is the number approved against the usage limits and stored in
	// replica_groups.approved_replica_count: Replicas, plus MaxSurge while the group replaces a
	// revision, as the environment may run that many more of them.
	Approved int32 `json:"approved,omitempty"`
	// Dependencies marks the access tokens and the addresses of the components the deployment
	// depends on, a hash of the ids of their rows and the URLs; empty with none.
	Dependencies string `json:"dependencies,omitempty"`
	// Asked is what the group asks for while replicas of sessions are replaced, when Replicas,
	// MaxSurge and MaxUnavailable are less than it (MigrationSteps); nil otherwise.
	Asked *GroupAsk `json:"asked,omitempty"`
	At    time.Time `json:"at"`
}

// GroupCounts are what the number of replicas of a group an environment runs is made from.
type GroupCounts struct {
	Primary bool
	// Replacing is set when the deployment has a target group beside the primary one.
	Replacing bool
	Strategy  string
	// Replicas is the number of replicas of the deployment.
	Replicas                      int32
	DesiredCurrent, DesiredTarget int32
	// Filling is set for a target group with no current revision yet. No rolling step sets the
	// counts of a group an environment runs, so it follows the count of the deployment.
	Filling bool
}

// Number is the number of replicas the environment runs.
func (c GroupCounts) Number() int32 {
	if c.Filling || (c.Primary && (!c.Replacing || c.Strategy == StrategyRolling)) {
		return c.Replicas
	}
	return c.DesiredCurrent + c.DesiredTarget
}

// GroupSteps are the steps of the replacement of the replicas of a group.
type GroupSteps struct{ MaxSurge, MaxUnavailable int32 }

// StepsOf returns the steps for n replicas: those of the rolling settings, the default ones for
// another strategy. At least one of them is above 0.
func StepsOf(strategy string, settings []byte, n int32) (GroupSteps, error) {
	if strategy != StrategyRolling {
		settings = nil
	}
	rolling, err := ParseRolling(settings)
	if err != nil {
		return GroupSteps{}, err
	}
	out := GroupSteps{MaxSurge: rolling.MaxSurge.Surge(n), MaxUnavailable: rolling.MaxUnavailable.Unavailable(n)}
	if out.MaxSurge == 0 && out.MaxUnavailable == 0 {
		out.MaxUnavailable = 1
	}
	return out, nil
}

// Due reports whether a group applied with a is applied again: something changed or recheck has
// passed since.
func (a *AppliedGroup) Due(want AppliedGroup, recheck time.Duration) bool {
	return !a.Same(want) || a.Approved != want.Approved || !a.Asked.equal(want.Asked) || want.At.Sub(a.At) >= recheck
}

// WithinApproval returns a with a surge of at most what its approved number holds beside the
// replicas, so that the environment is sent no surge that was not approved. With no surge and no
// unavailable replica, one replica may be unavailable.
func (a AppliedGroup) WithinApproval() AppliedGroup {
	a.MaxSurge = min(a.MaxSurge, max(a.Approved-a.Replicas, 0))
	if a.MaxSurge == 0 && a.MaxUnavailable == 0 {
		a.MaxUnavailable = 1
	}
	return a
}

// Holds reports whether applying want changes nothing the environment was asked for: it holds
// want already and no deletion was asked since.
func (r EnvironmentGroupRecord) Holds(want AppliedGroup) bool {
	return r.DeleteRequestedAt == nil && r.Applied.Same(want)
}

// Same reports whether a group applied with a holds what want asks for, whenever that was. The
// approved number is not sent to the environment and is not part of it.
func (a *AppliedGroup) Same(want AppliedGroup) bool {
	return a != nil && a.Target == want.Target && a.MaxSurge == want.MaxSurge && a.MaxUnavailable == want.MaxUnavailable &&
		a.Replicas == want.Replicas && a.Dependencies == want.Dependencies
}

// ApprovedMemory returns the device memory target was approved with, false when target is not
// the revision approved last.
func (r EnvironmentGroupRecord) ApprovedMemory(target deploymententity.RevisionID) (int64, bool) {
	if r.ApprovedRevision == nil || *r.ApprovedRevision != target {
		return 0, false
	}
	return r.ApprovedDeviceMemory, true
}

// JudgedGroupCodes are the failures that judge what a group asks for. A change of the deployment
// or of what it depends on is judged again within their backoff, and the number of an applied
// group can still be set within what is approved.
func JudgedGroupCodes() []string {
	return []string{CodeGroupLimit, CodeGroupWaiting, CodeGroupRefused, CodeGroupDesignatedAgents, CodeGroupCluster, CodeGroupReplacing}
}

// ReplicaCheck is a number of replicas a group asks to hold against the usage limits.
type ReplicaCheck struct {
	Group         ReplicaGroupID
	Owner         entity.UserID
	Project       entity.ProjectID
	Domain        entity.DomainID
	ResourceGroup entity.ResourceGroupID
	// Target is the revision the new replicas run.
	Target deploymententity.RevisionID
	// Approved is the number asked for.
	Approved int32
	// DeviceMemory is the memory of one whole device of Target.
	DeviceMemory int64
	// Surge is the part of Approved that is the surge of a replacement.
	Surge int32
	// Previous is what the replacement still holds of the revision it replaces; nil for none.
	Previous *PreviousApproval
}

// PreviousApproval is what was approved of the revision a replacement replaces.
type PreviousApproval struct {
	Revision     deploymententity.RevisionID `json:"revision_id"`
	Replicas     int32                       `json:"replicas"`
	DeviceMemory int64                       `json:"device_memory,omitempty"`
}

// HeldFailure is a failed call of a held apply.
type HeldFailure struct {
	At      time.Time `json:"at"`
	Code    string    `json:"code"`
	Message string    `json:"message"`
}

// Replacing is what tells whether a group replaces replicas while it is applied.
type Replacing struct {
	Target deploymententity.RevisionID
	// Current is the current revision of the group; nil for none.
	Current *deploymententity.RevisionID
	// Others is set while a replica of another revision than Target is reported.
	Others bool
	// Turning is EnvironmentGroupRecord.Turning.
	Turning bool
}

// Replaces reports whether applying in replaces replicas: a way back to the current revision
// does too, from the moment the other one was sent until no replica of it is reported.
func (r EnvironmentGroupRecord) Replaces(in Replacing) bool {
	return in.Current != nil && *in.Current != in.Target || in.Others || in.Turning || r.Mixed ||
		r.Sending != nil && *r.Sending != in.Target ||
		r.Applied != nil && r.Applied.Target != in.Target ||
		r.ApplyingTarget != nil && *r.ApplyingTarget != in.Target
}

// Due reports whether the group of the mark is applied with want: what it was applied with is
// due, its deletion was asked, or an apply began whose result is not recorded.
func (r EnvironmentGroupRecord) Due(want AppliedGroup, recheck time.Duration) bool {
	return r.Applied.Due(want, recheck) || r.DeleteRequestedAt != nil || r.ApplyingAt.After(r.Applied.At)
}

// ContainerResult is the content of the container of a revision, or why there is none.
type ContainerResult struct {
	Spec container.ContainerSpec
	// Drain is how long a replica waits for its termination after it left the requests.
	Drain time.Duration
	// Refusal is the reason the rules refuse the revision; empty when they do not.
	Refusal string
	// Waiting is the reason the revision cannot be applied yet; empty when it can.
	Waiting string
	// Code is the error code of Waiting; empty for CodeGroupWaiting.
	Code string
	// Wakes are the types whose Machines the caller wakes after the commit.
	Wakes []entity.Type
}

// GroupApply is one group to apply to its environment.
type GroupApply struct {
	EnvironmentID entity.ExecutionEnvironmentID
	Spec          replicagroup.ReplicaGroupSpec
	Applied       AppliedGroup
	// Held is set when Applied is not all the group asks for, because the usage limits refused
	// the increase or the content cannot be made. The failure row is written with the plan, and
	// the call writes none.
	Held bool
	// NumberOnly is set when the number of Applied alone is set in the environment, and Spec
	// names the group alone.
	NumberOnly bool
	// Withdrawable is set for a group with replicas of sessions that its environment has not
	// accepted and that no unanswered call may still make: a rejection hands it back to the
	// sessions.
	Withdrawable bool
	// PlannedAt is the ApplyingAt of the mark this apply was planned with.
	PlannedAt time.Time
}

// GroupApplies are the groups to apply, those a rule refused, whose failure row is written, and
// those held back because their environment was to be left out, of which nothing is written. A
// held apply may be in Applies and Refused both.
type GroupApplies struct {
	Applies []GroupApply
	Refused []ReplicaGroupID
	Held    []ReplicaGroupID
}

// GroupApplyResult is what the calls of one apply gave. Code is empty for success.
type GroupApplyResult struct {
	Apply         GroupApply
	Code, Message string
	// Withdrawn is set for a rejected group whose environment holds nothing of it any more.
	Withdrawn bool
}

// DueGroupDeletion is a marked group that ended, or has no revision to run, and whose
// environment has work.
type DueGroupDeletion struct {
	ID            ReplicaGroupID
	EnvironmentID entity.ExecutionEnvironmentID
	// ApplyingAt and DeleteRequestedAt are those of the mark when it was read; the mark ends
	// only when they did not change meanwhile.
	ApplyingAt        time.Time
	DeleteRequestedAt *time.Time
	// Confirm is set when enough time passed since the first deletion and the last apply, so that
	// an absent group ends the mark. Without it the deletion is the first one.
	Confirm bool
}

// GroupDeletionResult is what one pass did to a marked group that ended.
type GroupDeletionResult int

const (
	// GroupDeletionFailed made a call that did not succeed, so what it did is not known.
	GroupDeletionFailed GroupDeletionResult = iota
	// GroupDeletionAsked had the deletion accepted and the group not yet confirmed absent.
	GroupDeletionAsked
	// GroupDeletionGone confirmed the group absent.
	GroupDeletionGone
	// GroupDeletionSkipped made no call, as the environment did not answer in time before.
	GroupDeletionSkipped
)

// Unchanged reports whether the mark r is the one d was read from: no apply began and no deletion
// was recorded since.
func (d DueGroupDeletion) Unchanged(r EnvironmentGroupRecord) bool {
	sameDeletion := d.DeleteRequestedAt == nil && r.DeleteRequestedAt == nil ||
		d.DeleteRequestedAt != nil && r.DeleteRequestedAt != nil && d.DeleteRequestedAt.Equal(*r.DeleteRequestedAt)
	return sameDeletion && d.ApplyingAt.Equal(r.ApplyingAt)
}

// Kept returns the mark that stays after a call of a pass over d at now, and its state. A
// deletion of a group an apply began for since d was read may have taken it away, its result
// known or not, so that apply counts as unrecorded and the group is applied again.
func (d DueGroupDeletion) Kept(r EnvironmentGroupRecord, result GroupDeletionResult, now time.Time) (EnvironmentGroupRecord, string) {
	switch {
	case !r.ApplyingAt.Equal(d.ApplyingAt):
		r.ApplyingAt = now
		return r, EnvironmentGroupApplying
	case result != GroupDeletionFailed && r.DeleteRequestedAt == nil:
		r.DeleteRequestedAt = &now
	}
	return r, EnvironmentGroupDeleting
}

// Held is the highest number of replicas the environment accepted or may have taken.
func (r EnvironmentGroupRecord) Held() int32 {
	var out int32
	if r.Applied != nil {
		out = r.Applied.Replicas
	}
	if r.Highest != nil {
		out = max(out, *r.Highest)
	}
	return out
}

// Settled reports whether the last report is past the call that lowered the number: one asked
// more than callTimeout after it.
func (r EnvironmentGroupRecord) Settled(callTimeout time.Duration) bool {
	return r.ShrunkAt == nil || r.ReportedAt != nil && r.ReportedAt.After(r.ShrunkAt.Add(callTimeout))
}

// BegunApply is a call to apply that begins.
type BegunApply struct {
	Environment entity.ExecutionEnvironmentID
	// Apply is what the call sends.
	Apply AppliedGroup
	// Current is the current revision of the group, nil for none.
	Current *deploymententity.RevisionID
	// HasSessions is set for a group with replicas of sessions, and WithdrawWait is how long
	// after an unanswered call the environment may still take it.
	HasSessions  bool
	WithdrawWait time.Duration
}

// Begin returns the mark as the call of b begins, and whether a rejection of it may withdraw the
// group: its environment has accepted nothing and no earlier unanswered call can still be taken.
// A group applied again after its deletion was asked is not being deleted any more.
func (r EnvironmentGroupRecord) Begin(b BegunApply) (EnvironmentGroupRecord, bool) {
	at := b.Apply.At
	withdrawable := b.HasSessions && r.Applied == nil && (!r.Unanswered || at.Sub(r.ApplyingAt) >= b.WithdrawWait)
	r.Unanswered = r.Applied == nil
	if b.Apply.Replicas < r.Held() {
		r.ShrunkAt = &at
	}
	high := b.Apply.Replicas
	if r.Highest != nil {
		high = max(high, *r.Highest)
	}
	r.Highest = &high
	r.Mixed = r.Mixed || r.Sending != nil && *r.Sending != b.Apply.Target
	if r.Sending == nil || b.Current == nil || b.Apply.Target != *b.Current {
		r.Sending = &b.Apply.Target
	}
	r.EnvironmentID, r.ApplyingAt, r.DeleteRequestedAt = b.Environment, at, nil
	r.ApplyingTarget = &b.Apply.Target
	return r, withdrawable
}

// Unaccepted reports whether the environment has accepted nothing of the group and no call began
// after the one planned at plannedAt.
func (r EnvironmentGroupRecord) Unaccepted(plannedAt time.Time) bool {
	return r.Applied == nil && r.ApplyingAt.Equal(plannedAt)
}

// Accept returns the mark once the environment accepted applied at now.
func (r EnvironmentGroupRecord) Accept(applied AppliedGroup, now time.Time) EnvironmentGroupRecord {
	if applied.Replicas < r.Held() {
		r.ShrunkAt = &now
	}
	if r.Applied != nil && r.Applied.Target != applied.Target || r.Sending != nil && *r.Sending != applied.Target || r.Mixed {
		r.TurnedAt = &now
	}
	r.Applied, r.Highest, r.Sending, r.Mixed, r.HeldFailure = &applied, nil, nil, false, nil
	return r
}

// Turning reports whether no report asked more than callTimeout after TurnedAt has its replicas
// recorded: those of the other revision may not be in the records yet.
func (r EnvironmentGroupRecord) Turning(callTimeout time.Duration) bool {
	return r.TurnedAt != nil && (r.TurnSeenAt == nil || !r.TurnSeenAt.After(r.TurnedAt.Add(callTimeout)))
}

// Lost returns the mark after what the environment holds of the group may have been deleted at
// now, so that it is applied again.
func (r EnvironmentGroupRecord) Lost(now time.Time) EnvironmentGroupRecord {
	r.ApplyingAt = now
	return r
}
