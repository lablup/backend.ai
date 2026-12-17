package reconcile

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/worker"
)

// ErrStore is the error the fake lease store returns when told to fail.
var ErrStore = errors.New("store failed")

// scriptedLeases is a LeaseStore whose answers the test sets. Every call is sent on its
// channel.
type scriptedLeases struct {
	mu        sync.Mutex
	term      int64
	acquireOK bool
	renewOK   bool
	failRenew bool
	// panicAcquire makes TryAcquire panic until set is called.
	panicAcquire bool

	tries    chan struct{}
	renews   chan struct{}
	released chan worker.Lease
}

// offer records an event without blocking: a test that does not read the events must not stall the
// lease routine once the buffer is full.
func offer(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func newScriptedLeases() *scriptedLeases {
	return &scriptedLeases{
		acquireOK: true,
		renewOK:   true,
		tries:     make(chan struct{}, 16),
		renews:    make(chan struct{}, 16),
		released:  make(chan worker.Lease, 16),
	}
}

func (s *scriptedLeases) set(acquireOK, renewOK, failRenew bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acquireOK, s.renewOK, s.failRenew = acquireOK, renewOK, failRenew
	s.panicAcquire = false
}

func (s *scriptedLeases) TryAcquire(_ context.Context, name, holder string, _ time.Duration) (worker.Lease, bool, error) {
	defer func() { offer(s.tries) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.panicAcquire {
		panic("store panicked")
	}
	if !s.acquireOK {
		return worker.Lease{}, false, nil
	}
	s.term++
	return worker.Lease{Name: name, Holder: holder, Term: s.term}, true, nil
}

// Renew fails with a dead context, as the store call would.
func (s *scriptedLeases) Renew(ctx context.Context, _ worker.Lease, _ time.Duration) (bool, error) {
	defer func() { offer(s.renews) }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failRenew {
		return false, ErrStore
	}
	return s.renewOK, nil
}

// Release records l only with a live context, as the store can write only then.
func (s *scriptedLeases) Release(ctx context.Context, l worker.Lease) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.released <- l
	return nil
}

const leaseTTL = 30 * time.Second

func newClaim(s *scriptedLeases, c *fakeClock) *leaseClaim {
	return &leaseClaim{name: "thing", holder: "worker-1", ttl: leaseTTL, leases: s, clock: c, slots: &atomic.Int64{}}
}

func TestLeaseClaimAcquiresAndRenews(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	claim := newClaim(s, c)

	if !claim.hold(t.Context()) {
		t.Fatal("hold = false, want the lease acquired")
	}
	if !claim.hold(t.Context()) {
		t.Fatal("hold = false, want the lease renewed")
	}
	if len(s.tries) != 1 || len(s.renews) != 1 {
		t.Fatalf("tries = %d, renews = %d, want 1 and 1", len(s.tries), len(s.renews))
	}
}

func TestLeaseClaimTriesAgainWhileAnotherHolds(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	s.set(false, true, false)
	claim := newClaim(s, c)

	if claim.hold(t.Context()) {
		t.Fatal("hold = true, want false while another holds")
	}
	s.set(true, true, false)
	if !claim.hold(t.Context()) {
		t.Fatal("hold = false, want the lease acquired on the next hold")
	}
	if len(s.tries) != 2 {
		t.Fatalf("tries = %d, want 2", len(s.tries))
	}
}

func TestLeaseClaimDropsTheLostLease(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	claim := newClaim(s, c)
	claim.hold(t.Context())

	s.set(true, false, false)
	if claim.hold(t.Context()) {
		t.Fatal("hold = true, want false after Renew false")
	}
	if n := claim.slots.Load(); n != 0 {
		t.Fatalf("slots = %d after the lease was lost, want 0", n)
	}
	claim.release(t.Context())
	if len(s.released) != 0 {
		t.Fatal("released a lost lease")
	}
}

func TestLeaseClaimKeepsTheLeaseOnRenewErrorUntilItExpires(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	claim := newClaim(s, c)
	claim.hold(t.Context())

	s.set(true, true, true)
	c.Advance(leaseTTL - time.Second)
	if !claim.hold(t.Context()) {
		t.Fatal("hold = false, want the lease kept before it expires")
	}
	c.Advance(time.Second)
	renews := len(s.renews)
	if claim.hold(t.Context()) {
		t.Fatal("hold = true, want false once the lease expired")
	}
	if len(s.renews) != renews {
		t.Fatal("renewed an expired lease")
	}
	if n := claim.slots.Load(); n != 0 {
		t.Fatalf("slots = %d after the lease expired, want 0", n)
	}
}

func TestLeaseClaimReleasesAndAcquiresTheNextTerm(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	claim := newClaim(s, c)
	claim.release(t.Context())
	if len(s.released) != 0 {
		t.Fatal("released without a lease")
	}

	claim.hold(t.Context())
	claim.release(t.Context())
	if l := recv(t, s.released); l.Term != 1 || l.Name != "thing" || l.Holder != "worker-1" {
		t.Fatalf("released %+v, want term 1 of thing by worker-1", l)
	}
	claim.hold(t.Context())
	if claim.held == nil || claim.held.Term != 2 {
		t.Fatalf("held = %+v, want term 2", claim.held)
	}
}

func TestLeaseClaimWaitsADelayForEachSlotOfTheServer(t *testing.T) {
	s, c := newScriptedLeases(), newFakeClock()
	slots := &atomic.Int64{}
	first := &leaseClaim{name: "a", holder: "worker-1", ttl: leaseTTL, leases: s, clock: c, slots: slots, delay: time.Second}
	second := &leaseClaim{name: "b", holder: "worker-1", ttl: leaseTTL, leases: s, clock: c, slots: slots, delay: time.Second}

	if !first.hold(t.Context()) {
		t.Fatal("first hold = false, want the lease acquired without a wait")
	}
	done := make(chan bool, 1)
	go func() { done <- second.hold(t.Context()) }()
	// The server holds one lease: the second acquire waits one delay before it tries.
	c.awaitTimer(t)
	if at := c.nextTimer(); !at.Equal(c.Now().Add(time.Second)) || len(s.tries) != 1 {
		t.Fatalf("the second acquire waits until %v with %d tries, want one delay and no try yet", at, len(s.tries))
	}
	c.Advance(time.Second)
	if !recv(t, done) {
		t.Fatal("second hold = false, want the lease acquired after the delay")
	}
	if n := slots.Load(); n != 2 {
		t.Fatalf("slots = %d, want 2 held leases", n)
	}
	first.release(t.Context())
	s.set(false, true, false)
	third := &leaseClaim{name: "c", holder: "worker-1", ttl: leaseTTL, leases: s, clock: c, slots: slots, delay: time.Second}
	go func() { done <- third.hold(t.Context()) }()
	c.awaitTimer(t)
	c.Advance(time.Second)
	if recv(t, done) {
		t.Fatal("third hold = true, want another holder")
	}
	if n := slots.Load(); n != 1 {
		t.Fatalf("slots = %d, want 1 after a release and a failed acquire", n)
	}
}

func TestLeaseClaimFreesTheSlotOfAnAcquireThatEndsWithoutTheLease(t *testing.T) {
	cases := map[string]func(t *testing.T, s *scriptedLeases, c *fakeClock, claim *leaseClaim){
		"panic": func(t *testing.T, s *scriptedLeases, _ *fakeClock, claim *leaseClaim) {
			s.panicAcquire = true
			func() {
				defer func() { _ = recover() }()
				claim.hold(t.Context())
			}()
		},
		"context ends in the delay": func(t *testing.T, _ *scriptedLeases, c *fakeClock, claim *leaseClaim) {
			claim.slots.Add(1)
			defer claim.slots.Add(-1)
			h := holdRoutine{claim: claim, held: make(chan bool, 1)}
			run := startRun(t, h)
			c.awaitTimer(t)
			if err := run.Stop(); err != nil {
				t.Fatalf("hold = %v, want nil", err)
			}
			if recv(t, h.held) {
				t.Fatal("hold = true after the context ended in the delay")
			}
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			s, c := newScriptedLeases(), newFakeClock()
			claim := newClaim(s, c)
			claim.delay = time.Second
			run(t, s, c, claim)
			if n := claim.slots.Load(); n != 0 {
				t.Fatalf("slots = %d, want 0", n)
			}
		})
	}
}

// holdRoutine runs one hold of claim and sends its result on held.
type holdRoutine struct {
	claim *leaseClaim
	held  chan bool
}

func (h holdRoutine) Name() string { return "hold" }

func (h holdRoutine) Run(ctx context.Context) error {
	h.held <- h.claim.hold(ctx)
	return nil
}
