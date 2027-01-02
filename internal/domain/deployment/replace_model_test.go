package deployment_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
)

// The model runs the two Actions, the environment and the sessions in every order. The sessions
// run revision 0.

// replacementConfig is what a deployment asks at one time.
type replacementConfig struct {
	n, surge int32
	revision int8
	// unavailable is added to that of the model, for a change of the strategy.
	unavailable int32
}

// replacementCall is a call to apply, with what it was planned with; number is below zero for
// none. number, surge and unavailable are sent; base and askedSurge are asked, and migrating is
// set when sessions were left then.
type replacementCall struct {
	number, base, surge, unavailable, askedSurge, revision int8
	askedUnavailable                                       int8
	migrating                                              bool
}

type replacementState struct {
	// stage is the number of changes of the configuration so far.
	stage int8
	// shrunk is set from a lowered number until a report asked past it, passed once the call
	// that lowered it is over.
	shrunk, passed bool
	// serving and ending are the replicas of sessions that serve and those that are ending.
	serving, ending int8
	// number and ready are what the environment holds, fresh the ready ones of revision; the
	// rest of the ready ones run the other one.
	number, ready, fresh, revision int8
	// surged is set when what the environment took last has a surge, envUnavailable is its
	// unavailable number.
	surged         bool
	envUnavailable int8
	// turned is set from an accepted change of revision until a report asked past it, and
	// turnedPassed once the call timeout passed since.
	turned, turnedPassed bool
	// recorded are the ready ones in the records, which keep those gone from a report until the
	// wait of the missing ones passed; reported and reportedFresh are those of the last report.
	recorded, reported, reportedFresh int8
	// applied is the accepted call of the mark, highest the highest number not accepted.
	applied replacementCall
	highest int8
	call    replacementCall
	// sending is the revision of the calls not accepted, below zero for none: another one than
	// that of the sessions stays.
	sending int8
	// mixed is set while those calls had different revisions, and applying is the revision of
	// the last call.
	mixed    bool
	applying int8
}

type replacementModel struct {
	configs     [3]replacementConfig
	changes     int8
	unavailable int32
	// limits lets the usage limits refuse an increase.
	limits bool
	// settings are the rolling settings of each configuration.
	settings *[3][]byte
	// broken keeps the replicas of the environment of revision 0 from getting ready, stuck
	// those of the other one until the events that end well (finish).
	broken, stuck bool
}

func (m replacementModel) wanted(stage int8) (replacementConfig, deployment.GroupSteps) {
	c := m.configs[stage]
	steps := deployment.GroupSteps{MaxSurge: c.surge, MaxUnavailable: m.unavailable + c.unavailable}
	if steps.MaxSurge == 0 && steps.MaxUnavailable == 0 {
		steps.MaxUnavailable = 1
	}
	return c, steps
}

// floor is the smallest number set so far or next less the unavailable one, which is one where
// a configuration has neither surge nor unavailable number.
func (m replacementModel) floor(s replacementState) int32 {
	n, unavailable := m.configs[0].n, m.unavailable
	for i := range min(s.stage+1, m.changes) + 1 {
		n = min(n, m.configs[i].n)
		unavailable = max(unavailable, m.unavailable+m.configs[i].unavailable)
		if m.unavailable+m.configs[i].unavailable == 0 && m.configs[i].surge == 0 {
			unavailable = max(unavailable, 1)
		}
	}
	return max(0, n-unavailable)
}

// plan is the start of an apply, if one is due; refused asks the number the usage limits left.
func (m replacementModel) plan(s replacementState, refused bool) (replacementState, bool) {
	if s.call.number >= 0 {
		return s, false
	}
	c, steps := m.wanted(s.stage)
	n, revision, sessions := c.n, c.revision, int32(s.serving+s.ending)
	if refused {
		if s.applied.number < 0 || n <= int32(s.applied.base) {
			return s, false
		}
		n, revision = int32(s.applied.base), s.applied.revision
	}
	// The sessions run revision 0, the applied one while nothing is applied.
	current := revisionOf(0)
	base := max(0, s.applied.revision)
	want := deployment.AppliedGroup{Target: revisionOf(byte(revision)), Replicas: n, Approved: n, MaxSurge: steps.MaxSurge, MaxUnavailable: steps.MaxUnavailable}
	// What the worker knows of another revision was also reported.
	other := s.reported - s.reportedFresh
	if revision != s.revision {
		other = s.reportedFresh
	}
	if n > 0 && s.mark().Replaces(deployment.Replacing{Target: want.Target, Current: &current, Others: other > 0, Turning: s.turned}) {
		want.Approved += steps.MaxSurge
	}
	postponement := deployment.Postponement{Surge: steps.MaxSurge, Sessions: sessions, Ready: readyOf(s, base), Current: &current}
	if s.applied.number >= 0 {
		postponement.Applied = &deployment.AppliedGroup{Target: revisionOf(byte(s.applied.revision))}
	}
	want, postponed := postponement.Postpone(want.WithinApproval())
	if postponed {
		revision = base
	}
	held := int32(max(0, s.applied.number, s.highest))
	sent := deployment.MigrationSteps(want, deployment.SessionMigration{Sessions: sessions, Running: held, Steps: steps})
	call := replacementCall{
		number: int8(sent.Replicas), base: int8(n), surge: int8(sent.MaxSurge), unavailable: int8(sent.MaxUnavailable),
		askedSurge: int8(steps.MaxSurge), askedUnavailable: int8(steps.MaxUnavailable), revision: revision, migrating: sent.Asked != nil,
	}
	if call == s.applied && s.highest < 0 {
		return s, false
	}
	if int32(call.number) < held {
		s.shrunk, s.passed = true, false
	}
	s.call, s.highest = call, max(s.highest, call.number)
	mark, _ := s.mark().Begin(deployment.BegunApply{
		Apply: deployment.AppliedGroup{Target: revisionOf(byte(revision)), Replicas: int32(call.number)}, Current: &current,
	})
	s.sending, s.mixed, s.applying = revisionNumber(mark.Sending), mark.Mixed, revision
	return s, true
}

// knowsAnother reports whether the worker knows of a replica of the environment, or a call that
// may make one, of another revision than revision: by what it applied, sent and was reported.
func knowsAnother(s replacementState, revision int8) bool {
	other := s.reported - s.reportedFresh
	if revision != s.revision {
		other = s.reportedFresh
	}
	return s.applied.number >= 0 && s.applied.revision != revision || s.mixed || s.sending >= 0 && s.sending != revision || other > 0 || s.turned
}

// mark is what the worker marked of the calls of s.
func (s replacementState) mark() deployment.EnvironmentGroupRecord {
	var r deployment.EnvironmentGroupRecord
	of := func(n int8) *deploymententity.RevisionID {
		if n < 0 {
			return nil
		}
		revision := revisionOf(byte(n))
		return &revision
	}
	if s.applied.number >= 0 {
		r.Applied = &deployment.AppliedGroup{Target: revisionOf(byte(s.applied.revision)), Replicas: int32(s.applied.number)}
	}
	r.Sending, r.Mixed, r.ApplyingTarget = of(s.sending), s.mixed, of(s.applying)
	return r
}

// revisionNumber is the number revisionOf gave revision, below zero for none.
func revisionNumber(revision *deploymententity.RevisionID) int8 {
	if revision == nil {
		return -1
	}
	return int8(revision.UUID()[0]) - 1
}

// answer ends the call in flight: taken tells whether the environment took it, answered whether
// the worker learned that.
func (m replacementModel) answer(s replacementState, taken, answered bool) replacementState {
	if taken {
		s.number, s.surged, s.envUnavailable = s.call.number, s.call.surge > 0, s.call.unavailable
		// With two revisions, what was of the other one is of the one the environment runs now.
		if s.revision != s.call.revision {
			s.revision, s.fresh, s.reportedFresh = s.call.revision, s.ready-s.fresh, s.reported-s.reportedFresh
		}
		// The replicas of the other revision go first.
		s.ready = min(s.ready, s.number)
		s.fresh = min(s.fresh, s.ready)
	}
	if answered {
		mark := s.mark().Accept(deployment.AppliedGroup{Target: revisionOf(byte(s.call.revision)), Replicas: int32(s.call.number)}, time.Unix(1, 0))
		if mark.TurnedAt != nil {
			s.turned, s.turnedPassed = true, false
		}
		s.applied, s.highest, s.sending, s.mixed = s.call, -1, revisionNumber(mark.Sending), mark.Mixed
	}
	s.call = replacementCall{number: -1}
	return s
}

// replace is one pass of the replace_sessions Action.
func (m replacementModel) replace(s replacementState) (replacementState, bool) {
	if s.applied.number < 0 || s.serving == 0 {
		return s, false
	}
	c, _ := m.wanted(s.stage)
	record := deployment.EnvironmentGroupRecord{Applied: &deployment.AppliedGroup{
		Replicas: int32(s.applied.number), MaxSurge: int32(s.applied.surge), MaxUnavailable: int32(s.applied.unavailable),
	}}
	if s.applied.migrating {
		record.Applied.Asked = &deployment.GroupAsk{Replicas: int32(s.applied.base), MaxSurge: int32(s.applied.askedSurge), MaxUnavailable: int32(s.applied.askedUnavailable)}
	}
	revisions := []deploymententity.RevisionID{revisionOf(0), revisionOf(1)}
	record.Applied.Target = revisions[s.applied.revision]
	record.Mixed = s.mixed
	if s.sending >= 0 {
		record.Sending = &revisions[s.sending]
	}
	stop := int8(deployment.DueSessionReplacement{
		Counts:   deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: c.n},
		Settings: m.settings[s.stage], Record: record, Unsettled: s.shrunk, Turning: s.turned,
		Current: revisions[0], ReadyApplied: readyOf(s, s.applied.revision),
		Ready: int32(min(s.recorded, s.reported)), Live: int32(s.serving), Serving: int32(s.serving),
	}.Stop())
	s.serving, s.ending = s.serving-stop, s.ending+stop
	return s, stop > 0
}

// readyOf are the ready replicas of revision in the records and the last report.
func readyOf(s replacementState, revision int8) int32 {
	of := s.reportedFresh
	if revision != s.revision {
		of = s.reported - s.reportedFresh
	}
	return int32(max(0, min(s.recorded, of)))
}

func revisionOf(n byte) deploymententity.RevisionID {
	return entity.NewFieldID[deploymententity.RevisionKind](uuid.UUID{n + 1})
}

// report records a report of the environment.
func report(s replacementState) replacementState {
	s.reported, s.reportedFresh = s.ready, s.fresh
	s.recorded = max(s.recorded, s.ready)
	if s.turnedPassed {
		s.turned, s.turnedPassed = false, false
	}
	if s.passed {
		s.shrunk = false
	}
	return s
}

// makeWay is s after a replica of the other revision made way for one of the new, within the
// unavailable number; with a surge the new one is ready first. No report of it is made yet.
func (m replacementModel) makeWay(s replacementState) (replacementState, bool) {
	switch {
	case s.fresh >= s.ready:
	case s.surged:
		if m.gets(s.revision) {
			s.fresh++
			return s, true
		}
	case s.number-s.ready < s.envUnavailable:
		s.ready--
		return s, true
	}
	return s, false
}

// gets reports whether a replica of the environment of revision gets ready.
func (m replacementModel) gets(revision int8) bool {
	return (!m.broken || revision != 0) && (!m.stuck || revision == 0)
}

// next are the states one event after s.
func (m replacementModel) next(s replacementState, out []replacementState) []replacementState {
	out = out[:0]
	add := func(n replacementState) {
		if n != s {
			out = append(out, n)
		}
	}
	if s.stage < m.changes {
		c := s
		c.stage++
		add(c)
	}
	if p, ok := m.plan(s, false); ok {
		add(p)
	}
	if m.limits {
		if p, ok := m.plan(s, true); ok {
			add(p)
		}
	}
	if s.call.number >= 0 {
		add(m.answer(s, true, true))
		add(m.answer(s, true, false))
		add(m.answer(s, false, false))
	}
	if r, ok := m.replace(s); ok {
		add(r)
	}
	if s.ending > 0 {
		e := s
		e.ending--
		add(e)
	}
	if s.ready < s.number && m.gets(s.revision) {
		r := s
		r.ready++
		r.fresh++
		add(r)
	}
	if r, ok := m.makeWay(s); ok {
		add(report(r))
	}
	// Time passes with no report.
	if s.shrunk && !s.passed && s.call.number < 0 {
		t := s
		t.passed = true
		add(t)
	}
	if s.turned && !s.turnedPassed && s.call.number < 0 {
		t := s
		t.turnedPassed = true
		add(t)
	}
	add(report(s))
	// The missing ones stayed missing for the whole wait.
	if s.recorded > s.reported {
		o := s
		o.recorded = s.reported
		add(o)
	}
	return out
}

// finish runs every event that ends well until nothing is left to do.
func (m replacementModel) finish(s replacementState) bool {
	s.stage = m.changes
	c, _ := m.wanted(s.stage)
	for range 64 {
		if s.call.number >= 0 {
			s = m.answer(s, true, true)
		}
		s.ending, s.passed, s.turnedPassed = 0, true, s.turned
		switch {
		case !m.broken || s.revision != 0:
			s.ready, s.fresh = s.number, s.number
		case !s.surged:
			// The other revision makes way within the unavailable number.
			s.ready, s.fresh = max(0, min(s.ready, s.number-s.envUnavailable)), 0
		}
		s = report(s)
		s.recorded = s.reported
		if s.serving == 0 && s.number == int8(c.n) && s.applied.number == int8(c.n) && s.applied.revision == c.revision {
			return true
		}
		s, _ = m.plan(s, false)
		s, _ = m.replace(s)
	}
	return false
}

// freed is the most a call may ask beside the sessions of s.
func freed(s replacementState, call replacementCall) int32 {
	return max(0, int32(call.base+call.askedSurge-s.serving-s.ending), int32(s.applied.number), int32(s.highest))
}

// fits reports whether a call that raises the number stays, beside the sessions, within the
// asked number and its surge, its own approved surge left out.
func fits(s replacementState, call replacementCall) bool {
	if !call.migrating || int32(call.number) <= int32(max(0, s.applied.number, s.highest)) {
		return true
	}
	return s.serving+s.ending+call.number <= call.base+call.askedSurge && (call.surge == 0 || call.revision != 0 || s.revision != 0 || knowsAnother(s, 0))
}

// keeps reports whether the replacement from before to after leaves what the group needs now
// serving, by what the environment really has ready.
func (m replacementModel) keeps(before, after replacementState) bool {
	c, _ := m.wanted(before.stage)
	_, steps := m.wanted(before.stage)
	need := max(0, min(c.n, int32(before.applied.base))-steps.MaxUnavailable)
	return int32(after.serving+after.ready) >= min(need, int32(before.serving+before.ready))
}

func (m replacementModel) check(t *testing.T) bool {
	t.Helper()
	none := replacementCall{number: -1}
	start := replacementState{serving: int8(m.configs[0].n), applied: replacementCall{number: -1, revision: -1}, highest: -1, call: none, sending: -1, applying: -1}
	m.settings = &[3][]byte{}
	for i := range m.settings {
		_, steps := m.wanted(int8(i))
		m.settings[i] = []byte(fmt.Sprintf(`{"max_surge": {"count": %d}, "max_unavailable": {"count": %d}}`, steps.MaxSurge, steps.MaxUnavailable))
	}
	seen := map[replacementState]struct{}{start: {}}
	queue := []replacementState{start}
	var buf []replacementState
	for len(queue) > 0 {
		s := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		// Once no session is left the rolling of the environment is that of any group it runs.
		if got := int32(s.serving + s.ready); got < m.floor(s) && s.serving+s.ending > 0 {
			t.Errorf("%+v: %d serve, less than %d: %+v", m, got, m.floor(s), s)
			return false
		}
		if r, ok := m.replace(s); ok && !m.keeps(s, r) {
			t.Errorf("%+v: the replacement ends serving replicas past what the group needs: %+v -> %+v", m, s, r)
			return false
		}
		// While the group is turning, a replica removed is still reported until the next report.
		if r, ok := m.makeWay(s); ok && s.turned {
			if e, ok := m.replace(r); ok && !m.keeps(r, e) {
				t.Errorf("%+v: the replacement counts a replica that made way: %+v -> %+v", m, r, e)
				return false
			}
		}
		if !m.finish(s) {
			t.Errorf("%+v: the replacement does not end from %+v", m, s)
			return false
		}
		if p, ok := m.plan(s, false); ok && !fits(s, p.call) {
			t.Errorf("%+v: the environment is sent more than the sessions leave free: %+v -> %+v", m, s, p)
			return false
		}
		if p, ok := m.plan(s, true); ok && m.limits && int32(p.call.number) > freed(s, p.call) {
			t.Errorf("%+v: a refused increase is applied past what the sessions leave free: %+v -> %+v", m, s, p)
			return false
		}
		buf = m.next(s, buf)
		for _, n := range buf {
			if _, ok := seen[n]; !ok {
				seen[n] = struct{}{}
				queue = append(queue, n)
			}
		}
	}
	return true
}

// One change of the number and the surge at any time.
func TestTheReplacementKeepsTheReplicasThroughAChange(t *testing.T) {
	t.Parallel()
	const most = 4
	for n := int32(1); n <= most; n++ {
		t.Run(fmt.Sprintf("%d replicas", n), func(t *testing.T) {
			t.Parallel()
			for surge := range n + 1 {
				for unavailable := range n + 1 {
					for changedN := int32(0); changedN <= most; changedN++ {
						for changedSurge := range changedN + 1 {
							m := replacementModel{configs: [3]replacementConfig{{n: n, surge: surge}, {n: changedN, surge: changedSurge}}, changes: 1, unavailable: unavailable}
							if !m.check(t) {
								return
							}
						}
					}
				}
			}
		})
	}
}

// A new revision, then another change of the number and the surge, back to the earlier revision
// included, with increases the usage limits may refuse.
func TestTheReplacementKeepsTheReplicasThroughANewRevision(t *testing.T) {
	t.Parallel()
	const most = 3
	surges := func(n int32) []int32 { return slices.Compact([]int32{0, min(1, n)}) }
	for n := int32(1); n <= most; n++ {
		t.Run(fmt.Sprintf("%d replicas", n), func(t *testing.T) {
			t.Parallel()
			for _, surge := range surges(n) {
				for unavailable := range min(n, 1) + 1 {
					for _, secondSurge := range surges(n) {
						for third := int32(1); third <= most; third++ {
							for _, thirdSurge := range surges(third) {
								for _, back := range []int8{1, 0} {
									m := replacementModel{configs: [3]replacementConfig{
										{n: n, surge: surge},
										{n: n, surge: secondSurge, revision: 1},
										{n: third, surge: thirdSurge, revision: back},
									}, changes: 2, unavailable: unavailable, limits: true}
									if !m.check(t) {
										return
									}
									// A revision that never gets ready is replaced by the next one.
									m.broken = back != 0
									if !m.check(t) {
										return
									}
									// The new revision never gets ready.
									m.broken, m.stuck = false, true
									if !m.check(t) {
										return
									}
								}
							}
						}
					}
				}
			}
		})
	}
}

// A lowered number raised again and a raised one lowered again.
func TestTheReplacementKeepsTheReplicasThroughTwoChanges(t *testing.T) {
	t.Parallel()
	const most = 3
	surges := func(n int32) []int32 { return slices.Compact([]int32{0, min(1, n), n}) }
	for n := int32(1); n <= most; n++ {
		t.Run(fmt.Sprintf("%d replicas", n), func(t *testing.T) {
			t.Parallel()
			for surge := range n + 1 {
				for unavailable := range min(n, 2) + 1 {
					for second := int32(0); second <= most; second++ {
						for third := int32(0); third <= most; third++ {
							if (second-n)*(third-second) >= 0 {
								continue
							}
							for _, secondSurge := range surges(second) {
								for _, thirdSurge := range surges(third) {
									m := replacementModel{configs: [3]replacementConfig{{n: n, surge: surge}, {n: second, surge: secondSurge}, {n: third, surge: thirdSurge}}, changes: 2, unavailable: unavailable}
									if !m.check(t) {
										return
									}
								}
							}
						}
					}
				}
			}
		})
	}
}

// The number and the unavailable number of the strategy change during the replacement.
func TestTheReplacementKeepsTheReplicasThroughAChangeOfTheStrategy(t *testing.T) {
	t.Parallel()
	const most = 4
	for n := int32(1); n <= most; n++ {
		t.Run(fmt.Sprintf("%d replicas", n), func(t *testing.T) {
			t.Parallel()
			for before := int32(1); before <= n; before++ {
				for changedN := int32(1); changedN <= most; changedN++ {
					for after := range min(changedN, before) + 1 {
						m := replacementModel{configs: [3]replacementConfig{{n: n, unavailable: before}, {n: changedN, unavailable: after}}, changes: 1}
						if !m.check(t) {
							return
						}
					}
				}
			}
		})
	}
}
