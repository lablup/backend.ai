package reconcile

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// heldLeases acquires and renews every lease.
type heldLeases struct{}

func (heldLeases) TryAcquire(_ context.Context, name, holder string, _ time.Duration) (worker.Lease, bool, error) {
	return worker.Lease{Name: name, Holder: holder, Term: 1}, true, nil
}

func (heldLeases) Renew(context.Context, worker.Lease, time.Duration) (bool, error) { return true, nil }

func (heldLeases) Release(context.Context, worker.Lease) error { return nil }

// askMachine is a Machine with one Action that asks for each of its targets not left out.
type askMachine struct {
	clock *fakeClock
	// block, when set, holds each Apply until it is closed.
	block chan struct{}
	// retry makes the first Apply a Retry, and Candidates leaves the target out for the
	// Backoff as a store does.
	retry   bool
	retried map[entity.RuntimeID]time.Time

	mu      sync.Mutex
	targets []entity.RuntimeID
	asked   map[entity.RuntimeID][]time.Time
	scans   int
}

func newAskMachine(c *fakeClock, ids ...entity.RuntimeID) *askMachine {
	return &askMachine{clock: c, targets: ids, asked: map[entity.RuntimeID][]time.Time{}, retried: map[entity.RuntimeID]time.Time{}}
}

func (m *askMachine) Type() entity.Type                 { return thingType }
func (m *askMachine) Steps() []Step[string, string]     { return nil }
func (m *askMachine) Actions() []Action[string, string] { return []Action[string, string]{m} }
func (m *askMachine) Phase() string                     { return "ask" }
func (m *askMachine) State() string                     { return "s" }

func (m *askMachine) Current(_ context.Context, ids []entity.RuntimeID) ([]worker.Row[string, string], error) {
	rows := make([]worker.Row[string, string], 0, len(ids))
	for _, id := range ids {
		rows = append(rows, worker.Row[string, string]{ID: id, State: "s"})
	}
	return rows, nil
}

func (m *askMachine) Candidates(_ context.Context, backoff Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scans++
	var out []entity.RuntimeID
	for _, id := range m.targets {
		at, failed := m.retried[id]
		waiting := failed && m.clock.Now().Before(at.Add(backoff.Base))
		if !waiting && !slices.Contains(skip, id) && len(out) < limit {
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *askMachine) Apply(_ context.Context, rows []worker.Row[string, string]) ([]Result, error) {
	m.record(rows)
	if m.block != nil {
		<-m.block
	}
	out := make([]Result, len(rows))
	for i, r := range rows {
		out[i] = Result{Kind: m.result(r.ID)}
	}
	return out, nil
}

func (m *askMachine) result(id entity.RuntimeID) ResultKind {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.retried[id]; ok || !m.retry {
		return Done
	}
	m.retried[id] = m.clock.Now()
	return Retry
}

func (m *askMachine) record(rows []worker.Row[string, string]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		m.asked[r.ID] = append(m.asked[r.ID], m.clock.Now())
	}
}

func (m *askMachine) add(id entity.RuntimeID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.targets = append(m.targets, id)
}

func (m *askMachine) times(n byte) []time.Time { return m.askedAt(thingID(n)) }

func (m *askMachine) askedAt(id entity.RuntimeID) []time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asked[id])
}

func (m *askMachine) scanned() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.scans
}

// settle waits until the loop only waits for the clock.
func settle(c *fakeClock) {
	for {
		synctest.Wait()
		select {
		case <-c.armed:
		default:
			return
		}
	}
}

func advance(c *fakeClock, d time.Duration) {
	c.Advance(d)
	settle(c)
}

// startAsk runs a Worker with m until the test ends and returns it after the first scan.
func startAsk(t *testing.T, m *askMachine, poll time.Duration) *Worker {
	t.Helper()
	opts := testOptions()
	opts.PollInterval, opts.PollSlack = poll, poll/10
	return startAskWith(t, m, opts)
}

func startAskWith(t *testing.T, m *askMachine, opts Options) *Worker {
	t.Helper()
	w, err := NewWorker(
		Config{Holder: "worker-1", LeaseTTL: 1000 * time.Hour},
		Deps{Leases: heldLeases{}, Notifications: make(chan worker.Notification), Failures: newFakeFailures(m.clock), Clock: m.clock},
	)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	if err := Register(w, m, opts); err != nil {
		t.Fatalf("Register: %v", err)
	}
	// Before Run a touch has nothing to reach.
	w.Touch(thingID(1))
	w.TouchType(thingType)
	run := startRun(t, w)
	t.Cleanup(func() {
		if err := run.Stop(); err != nil {
			t.Errorf("run = %v, want nil", err)
		}
	})
	settle(m.clock)
	return w
}

func wantAsked(t *testing.T, m *askMachine, first, second int) {
	t.Helper()
	if a, b := len(m.times(1)), len(m.times(2)); a != first || b != second {
		t.Fatalf("asked %d and %d times, want %d and %d", a, b, first, second)
	}
}

func TestATouchedTargetIsAskedForAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeClock()
		m := newAskMachine(c, thingID(1), thingID(2))
		w := startAsk(t, m, time.Hour)
		advance(c, testGap)
		wantAsked(t, m, 1, 1)

		w.Touch(thingID(1), entity.RuntimeID{Type: "unknown"})
		settle(c)
		advance(c, testGap)
		wantAsked(t, m, 2, 1)

		w.TouchType(thingType)
		settle(c)
		advance(c, testGap)
		wantAsked(t, m, 3, 2)
	})
}

func TestATouchDuringTheHandlingIsNotLost(t *testing.T) {
	for name, touch := range map[string]func(*Worker){
		"one target": func(w *Worker) { w.Touch(thingID(1)) },
		"the type":   func(w *Worker) { w.TouchType(thingType) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newFakeClock()
				m := newAskMachine(c, thingID(1))
				m.block = make(chan struct{})
				w := startAsk(t, m, time.Hour)
				touch(w)
				settle(c)
				advance(c, testGap)
				if n := len(m.times(1)); n != 1 {
					t.Fatalf("asked %d times during the first handling, want 1", n)
				}

				close(m.block)
				settle(c)
				advance(c, testGap)
				advance(c, testGap)
				if n := len(m.times(1)); n != 2 {
					t.Fatalf("asked %d times after the touch during the handling, want 2", n)
				}
			})
		})
	}
}

// A wake-up just before a left out target comes back does not put it off for another interval.
func TestALeftOutTargetIsAskedForWithinThePollIntervalAfterOtherWakeUps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const poll = 10 * testGap
		c := newFakeClock()
		m := newAskMachine(c, thingID(1))
		w := startAsk(t, m, poll)
		for range 7 {
			advance(c, testGap)
		}
		m.add(thingID(2))
		w.Touch(thingID(2))
		settle(c)
		for range 13 {
			advance(c, testGap)
		}
		at := m.times(1)
		if len(at) < 2 {
			t.Fatalf("asked %d times in two intervals, want 2", len(at))
		}
		if gap := at[1].Sub(at[0]); gap < poll-poll/10 || gap > poll+2*testGap {
			t.Fatalf("asked again after %s, want the poll interval %s", gap, poll)
		}
	})
}

func TestWithNoChangeATargetIsAskedForOncePerPollInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const poll, rounds = 10 * testGap, 5
		c := newFakeClock()
		m := newAskMachine(c, thingID(1), thingID(2))
		startAsk(t, m, poll)
		for range rounds * 10 {
			advance(c, testGap)
		}
		for n := byte(1); n <= 2; n++ {
			at := m.times(n)
			if len(at) < rounds || len(at) > rounds+1 {
				t.Fatalf("target %d asked %d times in %d intervals", n, len(at), rounds)
			}
			for i := 1; i < len(at); i++ {
				if gap := at[i].Sub(at[i-1]); gap < poll-poll/10 || gap > poll+2*testGap {
					t.Fatalf("target %d asked again after %s, want %s less the slack at most", n, gap, poll)
				}
			}
		}
	})
}

func TestManyTouchesDoNotBlockAndMergeIntoOneScanPerGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const events, gaps = 1000, 10
		c := newFakeClock()
		m := newAskMachine(c, thingID(1))
		w := startAsk(t, m, time.Hour)
		before, asked := m.scanned(), len(m.times(1))
		for range gaps {
			for range events / gaps {
				w.Touch(thingID(1))
			}
			settle(c)
			advance(c, testGap)
		}
		advance(c, testGap)
		// A gap has a scan of the events and one that follows the handling.
		if n := m.scanned() - before; n > 2*gaps+2 {
			t.Fatalf("scanned %d times for %d events in %d gaps", n, events, gaps)
		}
		if n := len(m.times(1)) - asked; n < 1 || n > gaps+1 {
			t.Fatalf("asked %d times for %d events in %d gaps", n, events, gaps)
		}
	})
}

func TestATouchDoesNotWakeAStep(t *testing.T) {
	deps := loopDeps(newFakeClock(), newFakeFailures(newFakeClock()))
	s := newStepSession(fakeRunner{}, &typeSessions{}, deps)
	s.touch(thingID(1))
	s.touchAll()
	if woken(s) {
		t.Fatal("a touch woke a Step")
	}
}

// otherHolder is a LeaseStore whose leases another server holds.
type otherHolder struct{ heldLeases }

func (otherHolder) TryAcquire(context.Context, string, string, time.Duration) (worker.Lease, bool, error) {
	return worker.Lease{}, false, nil
}

func TestATouchOfAMachineThisServerDoesNotRunDoesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeClock()
		m := newAskMachine(c, thingID(1))
		w, err := NewWorker(
			Config{Holder: "worker-1", LeaseTTL: 1000 * time.Hour},
			Deps{Leases: otherHolder{}, Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c},
		)
		if err != nil {
			t.Fatalf("NewWorker: %v", err)
		}
		if err := Register(w, m, testOptions()); err != nil {
			t.Fatalf("Register: %v", err)
		}
		run := startRun(t, w)
		settle(c)
		w.Touch(thingID(1))
		w.TouchType(thingType)
		settle(c)
		advance(c, testGap)
		if n := m.scanned(); n != 0 {
			t.Errorf("scanned %d times with no lease, want 0", n)
		}
		if err := run.Stop(); err != nil {
			t.Errorf("run = %v, want nil", err)
		}
	})
}

func TestTargetsLeftOutAtDifferentTimesShareTheScans(t *testing.T) {
	// Each case has 1,000 targets asked for at even times over one interval.
	const targets = 1000
	for name, tc := range map[string]struct{ poll, scanGap, step time.Duration }{
		"further apart than the scan gap": {poll: 100 * time.Second, scanGap: 10 * time.Millisecond, step: 10 * time.Millisecond},
		"closer than the scan gap":        {poll: time.Minute, scanGap: 100 * time.Millisecond, step: 20 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newFakeClock()
				m := newAskMachine(c)
				opts := testOptions()
				opts.Batch, opts.ScanGap = targets, tc.scanGap
				opts.PollInterval, opts.PollSlack = tc.poll, tc.poll/10
				w := startAskWith(t, m, opts)
				pass := func(d time.Duration) {
					for range int(d / tc.step) {
						advance(c, tc.step)
					}
				}
				ids := make([]entity.RuntimeID, targets)
				for i := range ids {
					ids[i] = entity.RuntimeID{Type: thingType, UUID: uuid.Must(uuid.NewV7())}
					m.add(ids[i])
					w.Touch(ids[i])
					settle(c)
					pass(tc.poll / targets)
				}
				before := m.scanned()
				pass(tc.poll)
				// For each time a scan and the one that follows its requests, and one more of each.
				if n := m.scanned() - before; n > 2*int(tc.poll/opts.PollSlack)+2 {
					t.Fatalf("scanned %d times in a poll interval for %d targets", n, targets)
				}
				// The last targets were asked for at the start of that interval or just after it.
				pass(opts.PollSlack)
				for _, id := range ids {
					at := m.askedAt(id)
					if len(at) < 2 {
						t.Fatalf("asked %d times in an interval after the first", len(at))
					}
					for i := 1; i < len(at); i++ {
						d := at[i].Sub(at[i-1])
						if d > tc.poll+2*tc.scanGap || d < tc.poll-opts.PollSlack {
							t.Fatalf("asked again after %s, want %s less the slack at most", d, tc.poll)
						}
					}
				}
			})
		})
	}
}

func TestATouchDoesNotShortenABackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newFakeClock()
		m := newAskMachine(c, thingID(1))
		m.retry = true
		w := startAsk(t, m, testPoll)
		for c.Now().Sub(m.times(1)[0]) < testBase-2*testGap {
			w.Touch(thingID(1))
			settle(c)
			advance(c, testGap)
		}
		if n := len(m.times(1)); n != 1 {
			t.Fatalf("asked %d times within the backoff, want 1", n)
		}
		for range int((testPoll + 4*testGap) / testGap) {
			advance(c, testGap)
		}
		if n := len(m.times(1)); n != 2 {
			t.Fatalf("asked %d times a poll interval after the backoff, want 2", n)
		}
	})
}
