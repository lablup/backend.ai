package deployment

import (
	"slices"

	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// A replica group that runs as sessions in an environment that places its replicas is replaced
// step by step: the environment is scaled to the number the surge leaves free of sessions, and a
// session ends as the replicas of the environment get ready.

// PhaseReplaceSessions is the phase of the end of the sessions of a replica group that its
// environment replaces.
const PhaseReplaceSessions = "replace_sessions"

// MigrationNumber is the number of replicas an environment runs of a group of n replicas while
// sessions replicas of sessions, terminating ones included, have not ended. held is the number
// it may run already (EnvironmentGroupRecord.Held): a lower number or surge does not take away
// its replicas before the sessions ended, which the excess is taken from.
func MigrationNumber(n, surge, sessions, held int32) int32 {
	return max(0, min(n, n+surge-sessions), min(n, held))
}

// GroupAsk is the number and the steps a group asks for, before the places its sessions take are
// left out.
type GroupAsk struct {
	Replicas       int32 `json:"replicas"`
	MaxSurge       int32 `json:"max_surge"`
	MaxUnavailable int32 `json:"max_unavailable"`
}

func (a *GroupAsk) equal(b *GroupAsk) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Unreduced is a with the number and the steps the group asks for: what approvals and the held
// applies are computed from, as the sessions are no lower request of the user.
func (a AppliedGroup) Unreduced() AppliedGroup {
	if a.Asked != nil {
		a.Replicas, a.MaxSurge, a.MaxUnavailable = a.Asked.Replicas, a.Asked.MaxSurge, a.Asked.MaxUnavailable
		a.Asked = nil
	}
	return a
}

// SessionMigration is what the sessions of a group change of what its environment is sent.
type SessionMigration struct {
	// Sessions is the number of replicas of sessions that have not ended.
	Sessions int32
	// Running is the number the environment may run already (EnvironmentGroupRecord.Held).
	Running int32
	// Steps are the surge and the unavailable number the strategy gives the asked number, with
	// or without an approval of the surge.
	Steps GroupSteps
}

// MigrationSteps is a as the environment of a group with sessions is applied with it: the number
// the sessions leave free. Approved stays, and Asked keeps what the group asks for. The surge a is
// sent with, one its approval holds, stays: a revision replaces another one beside the overlap of
// the sessions. With no session it is a.
func MigrationSteps(a AppliedGroup, m SessionMigration) AppliedGroup {
	if m.Sessions == 0 {
		return a
	}
	a.Asked = &GroupAsk{Replicas: a.Replicas, MaxSurge: m.Steps.MaxSurge, MaxUnavailable: m.Steps.MaxUnavailable}
	a.Replicas = MigrationNumber(a.Asked.Replicas, m.Steps.MaxSurge, m.Sessions, m.Running)
	return a
}

// Postponement is what decides whether a new revision waits for the sessions to end.
type Postponement struct {
	// Surge is the surge the strategy gives the asked number.
	Surge int32
	// Sessions is the number of replicas of sessions that have not ended, Ready the ready
	// replicas of the environment of the revision applied now.
	Sessions, Ready int32
	// Applied is what the environment accepted last, nil before; Current is the current
	// revision of the group, nil for none.
	Applied *AppliedGroup
	Current *deploymententity.RevisionID
}

// Postpone returns what is applied of wanted while the sessions are replaced, true when its new
// revision waits: with no surge the sessions and the revision would each take the unavailable
// number. The revision of the sessions is applied then, with no surge. With no ready replica of
// it nothing can go down, and the new revision is applied.
func (p Postponement) Postpone(wanted AppliedGroup) (AppliedGroup, bool) {
	if p.Surge != 0 || p.Sessions == 0 || p.Ready == 0 {
		return wanted, false
	}
	base := p.Current
	if p.Applied != nil {
		base = &p.Applied.Target
	}
	if base == nil || *base == wanted.Target {
		return wanted, false
	}
	wanted.Target, wanted.Approved = *base, wanted.Replicas
	return wanted.WithinApproval(), true
}

// ReportedReady are the replicas of a report that are ready, or that it cannot tell of, sorted.
func ReportedReady(report replicagroup.ReplicaGroupReport) []string {
	out := []string{}
	for _, r := range report.Replicas {
		if r.State == replicagroup.ReplicaReady || r.State == replicagroup.ReplicaUnknown {
			out = append(out, r.ID)
		}
	}
	slices.Sort(out)
	return out
}

// SessionReplacement is what the end of the sessions of a group depends on.
type SessionReplacement struct {
	// Replicas is the number of replicas the group is applied with.
	Replicas int32
	// Steps are the surge and the unavailable number the group is applied with.
	Steps GroupSteps
	// Ready is the number of running replicas of the environment that take traffic.
	Ready int32
	// Rolling is set while the environment replaces its replicas with those of another revision
	// than the sessions run, which takes the unavailable number.
	Rolling bool
	// Live is the number of replicas of sessions that are creating or running, Serving those of
	// them that are running and take traffic.
	Live, Serving int32
}

// Stop is the number of replicas of sessions to end now, those that do not serve first. It keeps
// Replicas-Ready sessions, less the unavailable number with no surge, and never leaves less than
// Replicas-MaxUnavailable replicas serving.
func (r SessionReplacement) Stop() int32 {
	keep := r.Replicas - r.Ready
	if r.Steps.MaxSurge == 0 && !r.Rolling {
		// Without a surge and an unavailable number nothing could end.
		keep -= max(r.Steps.MaxUnavailable, 1)
	}
	surplus := max(0, r.Live-max(0, keep))
	spare := max(0, r.Serving+r.Ready-max(0, r.Replicas-r.Steps.MaxUnavailable))
	return min(surplus, r.Live-r.Serving+spare)
}

// DueSessionReplacement is a group with replicas of sessions that its environment replaces.
type DueSessionReplacement struct {
	// Counts are what the number of replicas of the group is made from now.
	Counts GroupCounts
	// Settings are the settings of the strategy of the deployment now.
	Settings []byte
	// Record is the mark of the group.
	Record EnvironmentGroupRecord
	// Unsettled is set while replicas the environment removed may still be recorded as ready:
	// no replica of it counts then, so that only the sessions past what the group needs end.
	Unsettled bool
	// Turning is EnvironmentGroupRecord.Turning.
	Turning bool
	// Current is the revision the sessions run, zero for none. ReadyApplied are those of Ready
	// that run the applied revision.
	Current      deploymententity.RevisionID
	ReadyApplied int32
	// Ready, Live and Serving are those of SessionReplacement.
	Ready, Live, Serving int32
}

// rolling reports whether the environment may replace its replicas with those of another
// revision: a call for another one than the sessions run or the applied one, the way back
// included, is not accepted yet, or an accepted one
// is not rolled out, back to the revision of the sessions included, or not reported yet.
func (d DueSessionReplacement) rolling() bool {
	if d.Current == (deploymententity.RevisionID{}) {
		return false
	}
	if d.Turning {
		return true
	}
	applied := d.Record.Applied
	sending := d.Record.Sending != nil && (*d.Record.Sending != d.Current || *d.Record.Sending != applied.Target)
	other := applied.Target != d.Current || d.Ready > d.ReadyApplied
	return sending || other && d.ReadyApplied < applied.Replicas
}

// Stop is the number of replicas of sessions to end now, the smaller of what the applied steps
// and those of the number and the strategy now end. A number raised past the applied one
// waits for its apply, as the usage limits may refuse it. The replicas of the environment count
// only up to the number it accepted, as those past it may be recorded late.
func (d DueSessionReplacement) Stop() int32 {
	applied := d.Record.Applied
	if applied == nil {
		return 0
	}
	asked := applied.Unreduced()
	n := d.Counts.Number()
	if n > asked.Replicas {
		// An applied number of 0 says nothing of how many replicas may end.
		if asked.Replicas == 0 {
			return 0
		}
		n = asked.Replicas
	}
	ready := min(d.Ready, applied.Replicas, n)
	// While the group is turning, those reported of another revision than the applied one may be gone.
	if d.Turning {
		ready = min(ready, d.ReadyApplied)
	}
	// A call for another revision than the applied one may be taken, which removes replicas of it.
	if d.Unsettled || d.Record.Sending != nil && *d.Record.Sending != applied.Target {
		ready = 0
	}
	now, err := StepsOf(d.Counts.Strategy, d.Settings, n)
	if err != nil {
		return 0
	}
	in := SessionReplacement{
		Replicas: n,
		Steps:    GroupSteps{MaxSurge: asked.MaxSurge, MaxUnavailable: asked.MaxUnavailable},
		Ready:    ready, Rolling: d.rolling(), Live: d.Live, Serving: d.Serving,
	}
	applies := in.Stop()
	in.Steps = now
	return min(applies, in.Stop())
}
