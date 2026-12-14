package reconcile

import (
	"context"
	"errors"
	"sync"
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
	defer func() { s.tries <- struct{}{} }()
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
	defer func() { s.renews <- struct{}{} }()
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
	return &leaseClaim{name: "global", holder: "worker-1", ttl: leaseTTL, leases: s, clock: c}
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
	if l := recv(t, s.released); l.Term != 1 || l.Name != "global" || l.Holder != "worker-1" {
		t.Fatalf("released %+v, want term 1 of global by worker-1", l)
	}
	claim.hold(t.Context())
	if claim.held == nil || claim.held.Term != 2 {
		t.Fatalf("held = %+v, want term 2", claim.held)
	}
}
