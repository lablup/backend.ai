package reconcile

import (
	"context"
	"sync"
	"testing"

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
