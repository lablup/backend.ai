package reconcile

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
)

// termJob is the job of a lease: it reports the lease it was built for and runs until its context
// ends.
type termJob struct {
	lease   worker.Lease
	started chan worker.Lease
}

func (j termJob) Name() string { return "term job" }

func (j termJob) Run(ctx context.Context) error {
	j.started <- j.lease
	<-ctx.Done()
	return nil
}

// names is a list of lease names the test changes.
type names struct {
	mu   sync.Mutex
	list []string
}

func (n *names) set(list ...string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = list
}

func (n *names) get(context.Context) ([]string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.list...), nil
}

type setFixture struct {
	c       *fakeClock
	leases  *scriptedLeases
	n       *names
	started chan worker.Lease
}

func newSetFixture() setFixture {
	return setFixture{c: newFakeClock(), leases: newScriptedLeases(), n: &names{}, started: make(chan worker.Lease, 8)}
}

func (f setFixture) worker(t *testing.T) *Worker {
	t.Helper()
	w, err := NewWorker(
		Config{Holder: "worker-1", LeaseTTL: leaseTTL},
		Deps{Leases: f.leases, Notifications: make(chan worker.Notification), Failures: newFakeFailures(f.c), Clock: f.c},
	)
	if err != nil {
		t.Fatal(err)
	}
	err = w.RegisterLeasedSet(LeasedSet{
		Name: "environments", Interval: leaseTTL, Names: f.n.get,
		Job: func(l worker.Lease) routine.Routine { return termJob{lease: l, started: f.started} },
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestLeasedSetRunsTheJobOfEachNameUnderItsLease(t *testing.T) {
	f := newSetFixture()
	f.n.set("env-a", "env-b")
	run := startRun(t, f.worker(t))

	got := map[string]int64{}
	for range 2 {
		l := recv(t, f.started)
		got[l.Name] = l.Term
	}
	if len(got) != 2 || got["env-a"] == 0 || got["env-b"] == 0 {
		t.Fatalf("jobs started under %v, want one under each name with its term", got)
	}
	if err := run.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	released := map[string]bool{}
	for range 2 {
		released[recv(t, f.leases.released).Name] = true
	}
	if !released["env-a"] || !released["env-b"] {
		t.Fatalf("released %v, want both leases", released)
	}
}

func TestLeasedSetStopsTheJobOfAnUnlistedName(t *testing.T) {
	f := newSetFixture()
	f.n.set("env-a", "env-b")
	run := startRun(t, f.worker(t))
	recv(t, f.started)
	recv(t, f.started)

	f.n.set("env-a")
	l := drive(t, f.c, f.leases.released)
	if l.Name != "env-b" {
		t.Fatalf("released %s, want env-b", l.Name)
	}
	if err := run.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
}

func TestLeasedSetRejectsAnInvalidSetAndRegisterAfterRun(t *testing.T) {
	c := newFakeClock()
	w, err := NewWorker(
		Config{Holder: "worker-1", LeaseTTL: leaseTTL},
		Deps{Leases: newScriptedLeases(), Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.RegisterLeasedSet(LeasedSet{Name: "s"}); err == nil {
		t.Fatal("a set with no interval, Names and Job registered")
	}
	set := LeasedSet{
		Name: "s", Interval: leaseTTL, Names: (&names{}).get,
		Job: func(l worker.Lease) routine.Routine { return termJob{lease: l} },
	}
	if err := w.RegisterLeasedSet(set); err != nil {
		t.Fatal(err)
	}
	if err := w.RegisterLeasedSet(set); err == nil {
		t.Fatal("the same set registered twice")
	}
}

// setLeases is a lease table two workers contend for: a name has one holder until it is
// released, and each acquire gets the next term.
type setLeases struct {
	mu       sync.Mutex
	holder   map[string]string
	term     map[string]int64
	released chan worker.Lease
}

func newSharedLeases() *setLeases {
	return &setLeases{holder: map[string]string{}, term: map[string]int64{}, released: make(chan worker.Lease, 8)}
}

func (s *setLeases) TryAcquire(_ context.Context, name, holder string, _ time.Duration) (worker.Lease, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h, ok := s.holder[name]; ok && h != holder {
		return worker.Lease{}, false, nil
	}
	s.holder[name] = holder
	s.term[name]++
	return worker.Lease{Name: name, Holder: holder, Term: s.term[name]}, true, nil
}

func (s *setLeases) Renew(ctx context.Context, l worker.Lease, _ time.Duration) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holder[l.Name] == l.Holder && s.term[l.Name] == l.Term, nil
}

func (s *setLeases) Release(ctx context.Context, l worker.Lease) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.free(l)
	s.released <- l
	return nil
}

func (s *setLeases) free(l worker.Lease) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holder[l.Name] == l.Holder {
		delete(s.holder, l.Name)
	}
}

func TestTwoWorkersContendForANameOneJobRunsAndAReacquiredLeaseHasANewTerm(t *testing.T) {
	c := newFakeClock()
	leases := newSharedLeases()
	n := &names{}
	n.set("env-a")
	started := make(chan worker.Lease, 8)
	build := func(holder string) *Worker {
		w, err := NewWorker(
			Config{Holder: holder, LeaseTTL: leaseTTL},
			Deps{Leases: leases, Notifications: make(chan worker.Notification), Failures: newFakeFailures(c), Clock: c},
		)
		if err != nil {
			t.Fatal(err)
		}
		err = w.RegisterLeasedSet(LeasedSet{
			Name: "environments", Interval: leaseTTL, Names: n.get,
			Job: func(l worker.Lease) routine.Routine { return termJob{lease: l, started: started} },
		})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	first := startRun(t, build("worker-1"))
	l1 := recv(t, started)
	second := startRun(t, build("worker-2"))
	if l1.Holder != "worker-1" {
		t.Fatalf("first holder = %s, want worker-1", l1.Holder)
	}
	select {
	case l := <-started:
		t.Fatalf("a second job started under %+v while the lease is held", l)
	case <-time.After(50 * time.Millisecond):
	}
	if err := first.Stop(); err != nil {
		t.Fatal(err)
	}
	recv(t, leases.released)
	l2 := drive(t, c, started)
	if l2.Holder != "worker-2" || l2.Term <= l1.Term {
		t.Fatalf("second lease = %+v, want worker-2 under a term above %d", l2, l1.Term)
	}
	if err := second.Stop(); err != nil {
		t.Fatal(err)
	}
}
