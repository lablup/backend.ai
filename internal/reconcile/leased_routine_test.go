package reconcile

import (
	"context"
	"testing"

	"github.com/lablup/backend.ai/internal/routine"
)

// blockingJob runs until its context ends, or returns at once when early is set. started
// and stopped receive the number of the run, counted from 1.
type blockingJob struct {
	early   bool
	panics  bool
	runs    int
	started chan int
	stopped chan int
}

func newBlockingJob() *blockingJob {
	return &blockingJob{started: make(chan int, 8), stopped: make(chan int, 8)}
}

func (j *blockingJob) Name() string { return "job" }

func (j *blockingJob) Run(ctx context.Context) error {
	j.runs++
	n := j.runs
	j.started <- n
	defer func() { j.stopped <- n }()
	if j.panics {
		panic("job panicked")
	}
	if j.early {
		return ErrStore
	}
	<-ctx.Done()
	return nil
}

// testRun is a routine started by a test. Its context ends with the test too.
type testRun struct {
	cancel context.CancelFunc
	done   chan error
}

func startRun(t *testing.T, r routine.Routine) *testRun {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	tr := &testRun{cancel: cancel, done: make(chan error, 1)}
	go func() { tr.done <- r.Run(ctx) }()
	return tr
}

// Stop ends the context of the routine and returns its result.
func (r *testRun) Stop() error {
	r.cancel()
	return <-r.done
}

func startLeasedRoutine(t *testing.T, s *scriptedLeases, j *blockingJob) (*fakeClock, *testRun) {
	t.Helper()
	c := newFakeClock()
	return c, startRun(t, &leasedRoutine{claim: newClaim(s, c), job: j})
}

// maxRounds bounds the rounds a test runs while it waits for a routine to return.
const maxRounds = 10

// nextRound fires the wait between two rounds.
func nextRound(t *testing.T, c *fakeClock) {
	t.Helper()
	c.awaitTimer(t)
	c.Advance(leaseTTL / 3)
}

func TestLeasedRoutineRunsTheJobAtOnceAndReleasesAtTheEnd(t *testing.T) {
	s, j := newScriptedLeases(), newBlockingJob()
	_, r := startLeasedRoutine(t, s, j)

	recv(t, j.started)
	if err := r.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	recv(t, j.stopped)
	if l := recv(t, s.released); l.Term != 1 {
		t.Fatalf("released term %d, want 1", l.Term)
	}
}

func TestLeasedRoutineStartsTheJobOnceTheLeaseIsAcquired(t *testing.T) {
	s, j := newScriptedLeases(), newBlockingJob()
	s.set(false, true, false)
	c, r := startLeasedRoutine(t, s, j)

	recv(t, s.tries)
	nextRound(t, c)
	recv(t, s.tries)
	if len(j.started) != 0 {
		t.Fatal("job started without the lease")
	}
	s.set(true, true, false)
	nextRound(t, c)
	if n := recv(t, j.started); n != 1 {
		t.Fatalf("job started run %d, want 1", n)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
}

func TestLeasedRoutineStopsTheJobWhenTheLeaseIsLost(t *testing.T) {
	s, j := newScriptedLeases(), newBlockingJob()
	c, r := startLeasedRoutine(t, s, j)

	recv(t, j.started)
	s.set(true, false, false)
	nextRound(t, c)
	if n := recv(t, j.stopped); n != 1 {
		t.Fatalf("job stopped run %d, want 1", n)
	}
	nextRound(t, c)
	if n := recv(t, j.started); n != 2 {
		t.Fatalf("job started again as run %d, want 2", n)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
	if l := recv(t, s.released); l.Term != 2 {
		t.Fatalf("released term %d, want 2; the lost term is not released", l.Term)
	}
}

// waitRestart runs rounds until the job starts again and returns the number of the run.
func waitRestart(t *testing.T, c *fakeClock, j *blockingJob) int {
	t.Helper()
	// The job sends on stopped just before it returns; rounds run until one sees it returned.
	c.awaitTimer(t)
	for i := 0; len(j.started) == 0; i++ {
		if i == maxRounds {
			t.Fatalf("job not started again after %d rounds", maxRounds)
		}
		c.Advance(leaseTTL / 3)
		c.awaitTimer(t)
	}
	return recv(t, j.started)
}

func TestLeasedRoutineRestartsTheJobThatReturned(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  *blockingJob
	}{
		{name: "error", job: &blockingJob{early: true, started: make(chan int, 8), stopped: make(chan int, 8)}},
		{name: "panic", job: &blockingJob{panics: true, started: make(chan int, 8), stopped: make(chan int, 8)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, j := newScriptedLeases(), tc.job
			c, r := startLeasedRoutine(t, s, j)

			recv(t, j.started)
			recv(t, j.stopped)
			if n := waitRestart(t, c, j); n != 2 {
				t.Fatalf("job started again as run %d, want 2", n)
			}
			if len(s.released) != 0 || len(s.tries) != 1 {
				t.Fatalf("released %d, tried %d, want the same lease kept", len(s.released), len(s.tries))
			}
			if err := r.Stop(); err != nil {
				t.Fatalf("run = %v, want nil", err)
			}
		})
	}
}

func TestLeasedRoutineKeepsRunningAfterARoundPanics(t *testing.T) {
	s, j := newScriptedLeases(), newBlockingJob()
	s.panicAcquire = true
	c, r := startLeasedRoutine(t, s, j)

	recv(t, s.tries)
	s.set(true, true, false)
	nextRound(t, c)
	if n := recv(t, j.started); n != 1 {
		t.Fatalf("job started run %d, want 1", n)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("run = %v, want nil", err)
	}
}
