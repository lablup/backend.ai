package leasestore_test

import (
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/worker"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
)

const (
	ttl   = time.Minute
	name  = "global"
	racer = 8
)

func newStore(t *testing.T) (*leasestore.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s, err := leasestore.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func acquire(t *testing.T, s *leasestore.Store, holder string) (worker.Lease, bool) {
	t.Helper()
	l, ok, err := s.TryAcquire(t.Context(), name, holder, ttl)
	if err != nil {
		t.Fatal(err)
	}
	return l, ok
}

// release releases l. The release is the operation under test, so it runs in a defer as
// every release does.
func release(t *testing.T, s *leasestore.Store, l worker.Lease) {
	t.Helper()
	defer func() {
		if err := s.Release(t.Context(), l); err != nil {
			t.Fatal(err)
		}
	}()
}

// expire moves the expiry of the lease into the past, as the time passing would.
func expire(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `UPDATE leases SET expires_at = now() - interval '1 second' WHERE name = $1`, name); err != nil {
		t.Fatal(err)
	}
}

func TestNewRejectsANilPool(t *testing.T) {
	if _, err := leasestore.New(nil); err == nil {
		t.Error("a nil pool was accepted")
	}
}

func TestOneOfConcurrentHoldersAcquires(t *testing.T) {
	s, _ := newStore(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var won []worker.Lease
	for i := range racer {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, ok, err := s.TryAcquire(t.Context(), name, "worker-"+string(rune('a'+i)), ttl)
			if err != nil {
				t.Error(err)
				return
			}
			if ok {
				mu.Lock()
				defer mu.Unlock()
				won = append(won, l)
			}
		}()
	}
	wg.Wait()
	if len(won) != 1 || won[0].Term != 1 {
		t.Fatalf("acquired %v, want one lease with term 1", won)
	}
}

func TestALeaseThatHasNotExpiredIsNotAcquired(t *testing.T) {
	s, _ := newStore(t)
	if _, ok := acquire(t, s, "worker-1"); !ok {
		t.Fatal("first acquire failed")
	}
	if _, ok := acquire(t, s, "worker-2"); ok {
		t.Error("another holder acquired a held lease")
	}
	if _, ok := acquire(t, s, "worker-1"); ok {
		t.Error("the same holder acquired its lease again before it expired")
	}
}

func TestAnExpiredLeaseIsTakenAndTheOldTermIsLost(t *testing.T) {
	s, pool := newStore(t)
	old, _ := acquire(t, s, "worker-1")
	expire(t, pool)
	l, ok := acquire(t, s, "worker-2")
	if !ok || l.Term != old.Term+1 || l.Holder != "worker-2" {
		t.Fatalf("acquired %+v, %v; want worker-2 with term %d", l, ok, old.Term+1)
	}
	if renewed, err := s.Renew(t.Context(), old, ttl); err != nil || renewed {
		t.Fatalf("renew of the old term = %v, %v; want false", renewed, err)
	}
	release(t, s, old)
	if _, ok := acquire(t, s, "worker-1"); ok {
		t.Error("the release of the old term expired the new lease")
	}
	if renewed, err := s.Renew(t.Context(), l, ttl); err != nil || !renewed {
		t.Fatalf("renew of the new term = %v, %v; want true", renewed, err)
	}
}

func TestRenewKeepsAnExpiredLeaseNobodyTook(t *testing.T) {
	s, pool := newStore(t)
	l, _ := acquire(t, s, "worker-1")
	expire(t, pool)
	if renewed, err := s.Renew(t.Context(), l, ttl); err != nil || !renewed {
		t.Fatalf("renew = %v, %v; want true while the term is unchanged", renewed, err)
	}
	if _, ok := acquire(t, s, "worker-2"); ok {
		t.Error("another holder acquired a renewed lease")
	}
}

func TestReleaseLetsTheNextAcquireRaiseTheTerm(t *testing.T) {
	s, _ := newStore(t)
	l, _ := acquire(t, s, "worker-1")
	release(t, s, l)
	next, ok := acquire(t, s, "worker-1")
	if !ok || next.Term != l.Term+1 {
		t.Fatalf("acquired %+v, %v after release; want term %d", next, ok, l.Term+1)
	}
}
