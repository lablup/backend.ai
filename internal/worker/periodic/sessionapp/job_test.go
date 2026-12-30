package sessionappjob_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
	sessionappjob "github.com/lablup/backend.ai/internal/worker/periodic/sessionapp"
)

const (
	secretValue = "s3cr3t-value"
	waitFor     = 10 * time.Second
)

// clock is the wall clock moved by advance, whose After returns soon.
type clock struct {
	mu     sync.Mutex
	offset time.Duration
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.offset)
}

func (c *clock) After(d time.Duration) <-chan time.Time {
	return time.After(min(d, 2*time.Millisecond))
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

type finished struct {
	app    string
	status session.AppRequestStatus
	reason string
}

// store keeps the requests in memory in the order they were added.
type store struct {
	// clock, when set, gives how long a request has been running.
	clock    *clock
	since    map[session.AppRequestID]time.Time
	mu       sync.Mutex
	pending  []session.AppJob
	running  []session.AppJob
	finished chan finished
	// fail, when set, is asked at the start of each operation; op is its name.
	fail func(op string) error
	// lost, when set, makes the next Claim return it after the request became running.
	lost error
	// stale are ids Running returns beside those of the running requests.
	stale []session.AppRequestID
	// read is sent after each Running, when set.
	read chan struct{}
}

func (s *store) failure(op string) error {
	if s.fail == nil {
		return nil
	}
	return s.fail(op)
}

func newStore() *store {
	return &store{since: map[session.AppRequestID]time.Time{}, finished: make(chan finished, 16)}
}

func request(app string) session.AppJob {
	return session.AppJob{
		ID: entity.NewFieldID[session.AppRequestKind](uuid.Must(uuid.NewV7())), AppName: app, Operation: session.AppStart,
		Environ: map[string]string{"TOKEN": secretValue}, SessionState: session.StateRunning, KernelState: session.StateRunning,
	}
}

// commit records a request that is running, as a claim that committed late.
func (s *store) commit(job session.AppJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = append(s.running, job)
}

func (s *store) add(jobs ...session.AppJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, jobs...)
}

func (s *store) Claim(context.Context) (session.AppJob, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failure("claim"); err != nil {
		return session.AppJob{}, false, err
	}
	for i, p := range s.pending {
		if slices.ContainsFunc(s.running, func(r session.AppJob) bool { return r.AppName == p.AppName }) {
			continue
		}
		s.pending = slices.Delete(s.pending, i, i+1)
		s.running = append(s.running, p)
		if s.clock != nil {
			s.since[p.ID] = s.clock.Now()
		}
		if err := s.lost; err != nil {
			s.lost = nil
			return session.AppJob{}, false, err
		}
		return p, true, nil
	}
	return session.AppJob{}, false, nil
}

func (s *store) Running(context.Context) ([]session.AppRequestID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failure("running"); err != nil {
		return nil, err
	}
	ids := slices.Clone(s.stale)
	for _, r := range s.running {
		ids = append(ids, r.ID)
	}
	if s.read != nil {
		s.read <- struct{}{}
	}
	return ids, nil
}

func (s *store) Get(_ context.Context, id session.AppRequestID) (session.AppJob, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failure("get"); err != nil {
		return session.AppJob{}, false, err
	}
	for _, r := range s.running {
		if r.ID == id {
			if at, ok := s.since[id]; ok {
				r.Running = s.clock.Now().Sub(at)
			}
			return r, true, nil
		}
	}
	return session.AppJob{}, false, nil
}

func (s *store) Finish(_ context.Context, id session.AppRequestID, status session.AppRequestStatus, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.failure("finish"); err != nil {
		return err
	}
	i := slices.IndexFunc(s.running, func(r session.AppJob) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	app := s.running[i].AppName
	s.running = slices.Delete(s.running, i, i+1)
	s.finished <- finished{app: app, status: status, reason: reason}
	return nil
}

// apps answers each call with answer and sends the app and the operation on called.
type apps struct {
	answer func(ctx context.Context, app string) (session.AppReply, error)
	called chan string
}

func newApps(answer func(ctx context.Context, app string) (session.AppReply, error)) *apps {
	return &apps{answer: answer, called: make(chan string, 1024)}
}

func (a *apps) StartApp(ctx context.Context, _ *entity.ExecutionEnvironmentID, r session.AppStartRequest) (session.AppReply, error) {
	a.called <- "start " + r.AppName
	return a.answer(ctx, r.AppName)
}

func (a *apps) StopApp(ctx context.Context, _ *entity.ExecutionEnvironmentID, t session.AppTarget) (session.AppReply, error) {
	a.called <- "stop " + t.AppName
	return a.answer(ctx, t.AppName)
}

func succeed(context.Context, string) (session.AppReply, error) { return session.AppReply{}, nil }

// running are the parts of a job that run.
type running struct {
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func (r *running) Stop() {
	r.cancel()
	r.wg.Wait()
}

func deps(s *store, a *apps, c reconcile.Clock) sessionappjob.Deps {
	return sessionappjob.Deps{Store: s, Apps: a, Clock: c}
}

var ErrDatabase = errors.New("the database does not answer")

// once fails the first operation op.
func once(op string) func(string) error {
	done := false
	return func(got string) error {
		if got != op || done {
			return nil
		}
		done = true
		return ErrDatabase
	}
}

// run runs the parts of a job until the returned stop is called or the test ends.
func run(t *testing.T, d sessionappjob.Deps, o sessionappjob.Options) (stop func()) {
	t.Helper()
	return start(t, newJob(t, d, o))
}

func newJob(t *testing.T, d sessionappjob.Deps, o sessionappjob.Options) *sessionappjob.Job {
	t.Helper()
	job, err := sessionappjob.New(d, o)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

// start runs the parts of job until the returned stop is called or the test ends.
func start(t *testing.T, job *sessionappjob.Job) (stop func()) {
	t.Helper()
	r := &running{}
	var ctx context.Context
	ctx, r.cancel = context.WithCancel(t.Context())
	for _, p := range job.Parts() {
		r.wg.Go(func() {
			if err := p.Run(ctx); err != nil {
				t.Errorf("%s: %v", p.Name(), err)
			}
		})
	}
	t.Cleanup(r.Stop)
	return r.Stop
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(waitFor):
		t.Fatal("nothing arrived")
		var zero T
		return zero
	}
}

func TestAnAnswerEndsTheRequest(t *testing.T) {
	long := strings.Repeat("x", session.MaxAppErrorSize+1)
	for name, tc := range map[string]struct {
		reply  session.AppReply
		status session.AppRequestStatus
		reason string
	}{
		"success":               {status: session.AppRequestSucceeded},
		"the app failed":        {reply: session.AppReply{Failed: true, Reason: "no port"}, status: session.AppRequestFailed, reason: "no port"},
		"rejected":              {reply: session.AppReply{Rejected: true, Code: session.AppCodeBadAnswer, Reason: "the answer of the kernel is too large"}, status: session.AppRequestFailed, reason: "the answer of the kernel is too large"},
		"a reason with a value": {reply: session.AppReply{Failed: true, Reason: "bad s3cr3t-\nvalue"}, status: session.AppRequestFailed, reason: "the reason is left out: it holds a value of the request"},
		"a value split by NUL":  {reply: session.AppReply{Failed: true, Reason: "bad s3\x00cr"}, status: session.AppRequestFailed, reason: "the reason is left out: it holds a value of the request"},
		"a value split by a byte that is no text": {reply: session.AppReply{Failed: true, Reason: "bad s3\xffcr"}, status: session.AppRequestFailed, reason: "the reason is left out: it holds a value of the request"},
		"a reason over the size":                  {reply: session.AppReply{Failed: true, Reason: long}, status: session.AppRequestFailed, reason: long[:session.MaxAppErrorSize]},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore()
			job := request("ttyd")
			job.Environ = map[string]string{"TOKEN": secretValue, "PIN": "s3cr"}
			s.add(job)
			a := newApps(func(context.Context, string) (session.AppReply, error) { return tc.reply, nil })
			run(t, deps(s, a, &clock{}), sessionappjob.Options{})
			got := receive(t, s.finished)
			if got.status != tc.status || got.reason != tc.reason {
				t.Errorf("finished %s %q, want %s %q", got.status, got.reason, tc.status, tc.reason)
			}
		})
	}
}

func TestARequestOfAnEndedKernelFailsWithoutACall(t *testing.T) {
	for name, change := range map[string]func(*session.AppJob){
		"ended session":   func(j *session.AppJob) { j.SessionState = session.StateTerminated },
		"ending kernel":   func(j *session.AppJob) { j.KernelState = session.StateTerminating },
		"replaced kernel": func(j *session.AppJob) { j.Replaced = true },
		"unreadable":      func(j *session.AppJob) { j.Unreadable = true },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore()
			job := request("ttyd")
			change(&job)
			s.add(job)
			a := newApps(succeed)
			run(t, deps(s, a, &clock{}), sessionappjob.Options{})
			if got := receive(t, s.finished); got.status != session.AppRequestFailed || got.reason == "" {
				t.Errorf("finished %s %q, want failed with a reason", got.status, got.reason)
			}
			if len(a.called) != 0 {
				t.Error("the kernel was called")
			}
		})
	}
}

// The requests of one app run one at a time in order; another app does not wait.
func TestTheRequestsOfOneAppRunInOrder(t *testing.T) {
	s := newStore()
	start, stopIt, again := request("a"), request("a"), request("a")
	stopIt.Operation = session.AppStop
	s.add(start, stopIt, again, request("b"))
	release := make(chan struct{})
	a := newApps(func(ctx context.Context, app string) (session.AppReply, error) {
		if app == "a" {
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return session.AppReply{}, nil
	})
	run(t, deps(s, a, &clock{}), sessionappjob.Options{})
	if got := receive(t, s.finished); got.app != "b" {
		t.Fatalf("finished %s first, want b", got.app)
	}
	first := []string{receive(t, a.called), receive(t, a.called)}
	slices.Sort(first)
	if !slices.Equal(first, []string{"start a", "start b"}) {
		t.Fatalf("calls = %v", first)
	}
	close(release)
	for _, want := range []string{"stop a", "start a"} {
		if got := receive(t, a.called); got != want {
			t.Fatalf("call = %s, want %s", got, want)
		}
	}
}

// A request waiting for its next attempt takes no executor, and fails with the last reason once
// the window has passed.
func TestAnErrorIsTriedAgainUntilTheWindowPasses(t *testing.T) {
	c := &clock{}
	s := newStore()
	s.clock = c
	s.add(request("bad"))
	a := newApps(func(_ context.Context, app string) (session.AppReply, error) {
		if app == "bad" {
			return session.AppReply{}, errors.New("cannot connect, sent " + secretValue)
		}
		return session.AppReply{}, nil
	})
	run(t, deps(s, a, c), sessionappjob.Options{Concurrency: 1, Window: time.Hour, BackoffBase: time.Minute, BackoffMax: time.Minute})
	receive(t, a.called)
	s.add(request("good"))
	if got := receive(t, s.finished); got.app != "good" || got.status != session.AppRequestSucceeded {
		t.Fatalf("finished %+v, want good to succeed", got)
	}
	receive(t, a.called)
	c.advance(2 * time.Minute)
	if got := receive(t, a.called); got != "start bad" {
		t.Fatalf("call = %s, want the retry", got)
	}
	c.advance(2 * time.Hour)
	got := receive(t, s.finished)
	if got.status != session.AppRequestFailed || got.reason != "the reason is left out: it holds a value of the request" {
		t.Errorf("finished %s %q", got.status, got.reason)
	}
}

func TestARunningRequestPastTheWindowFailsWithoutACall(t *testing.T) {
	s := newStore()
	job := request("ttyd")
	job.Running = time.Hour
	s.running = append(s.running, job)
	a := newApps(succeed)
	run(t, deps(s, a, &clock{}), sessionappjob.Options{})
	if got := receive(t, s.finished); got.status != session.AppRequestFailed || got.reason == "" {
		t.Errorf("finished %s %q, want failed with a reason", got.status, got.reason)
	}
	if len(a.called) != 0 {
		t.Error("the kernel was called")
	}
}

// A job that is stopped during a call writes nothing, and the next one handles the request again.
func TestAStoppedJobWritesNothing(t *testing.T) {
	s := newStore()
	s.add(request("ttyd"))
	a := newApps(func(ctx context.Context, _ string) (session.AppReply, error) {
		<-ctx.Done()
		return session.AppReply{}, nil
	})
	stop := run(t, deps(s, a, &clock{}), sessionappjob.Options{})
	receive(t, a.called)
	stop()
	if len(s.finished) != 0 {
		t.Fatal("a stopped job ended the request")
	}
	run(t, deps(s, newApps(succeed), &clock{}), sessionappjob.Options{})
	if got := receive(t, s.finished); got.status != session.AppRequestSucceeded {
		t.Errorf("finished %s, want succeeded", got.status)
	}
}

// A claim whose commit is not known is found by the read of the running requests that follows.
func TestAClaimWithAnUnknownCommitIsFoundAgain(t *testing.T) {
	s := newStore()
	s.lost = ErrDatabase
	s.add(request("ttyd"))
	run(t, deps(s, newApps(succeed), &clock{}), sessionappjob.Options{Rescan: time.Hour})
	if got := receive(t, s.finished); got.status != session.AppRequestSucceeded {
		t.Errorf("finished %s, want succeeded", got.status)
	}
}

// A claim that committed after the read that followed its error is found by the periodic read.
func TestAClaimThatCommitsLateIsFoundByThePeriodicRead(t *testing.T) {
	s := newStore()
	s.fail = once("claim")
	s.read = make(chan struct{}, 1024)
	c := &clock{}
	a := newApps(succeed)
	run(t, deps(s, a, c), sessionappjob.Options{Rescan: time.Hour})
	receive(t, s.read)
	receive(t, s.read)
	s.commit(request("ttyd"))
	c.advance(2 * time.Hour)
	if got := receive(t, s.finished); got.status != session.AppRequestSucceeded {
		t.Errorf("finished %s, want succeeded", got.status)
	}
}

// A read of the running requests may hold one that has finished since: it is not called.
func TestAFinishedRequestOfAnOldReadIsNotCalled(t *testing.T) {
	s := newStore()
	s.stale = []session.AppRequestID{request("gone").ID}
	s.add(request("ttyd"))
	a := newApps(succeed)
	run(t, deps(s, a, &clock{}), sessionappjob.Options{})
	receive(t, s.finished)
	if got := receive(t, a.called); got != "start ttyd" || len(a.called) != 0 {
		t.Errorf("calls = %s and %d more, want start ttyd alone", got, len(a.called))
	}
}

// A result whose write failed is written again without a call, past the window too.
func TestAResultIsKeptUntilItIsWritten(t *testing.T) {
	c := &clock{}
	s := newStore()
	s.clock = c
	first := once("finish")
	s.fail = func(op string) error {
		err := first(op)
		if err != nil {
			c.advance(2 * time.Hour)
		}
		return err
	}
	s.add(request("ttyd"))
	a := newApps(succeed)
	run(t, deps(s, a, c), sessionappjob.Options{Window: time.Hour, BackoffBase: time.Nanosecond})
	if got := receive(t, s.finished); got.status != session.AppRequestSucceeded || got.reason != "" {
		t.Errorf("finished %s %q, want succeeded", got.status, got.reason)
	}
	if len(a.called) != 1 {
		t.Errorf("calls = %d, want 1", len(a.called))
	}
}

func TestAFailedReadOfARequestIsTriedAgain(t *testing.T) {
	s := newStore()
	s.fail = once("get")
	s.running = append(s.running, request("ttyd"))
	run(t, deps(s, newApps(succeed), &clock{}), sessionappjob.Options{BackoffBase: time.Nanosecond})
	if got := receive(t, s.finished); got.status != session.AppRequestSucceeded {
		t.Errorf("finished %s, want succeeded", got.status)
	}
}

// heldClock sends each wait on waits and ends it when the test sends on fire.
type heldClock struct {
	waits chan time.Duration
	fire  chan time.Time
}

func (heldClock) Now() time.Time { return time.Unix(0, 0) }

func (c heldClock) After(d time.Duration) <-chan time.Time {
	c.waits <- d
	return c.fire
}

// Wake reads a new request before the poll, and calls no request that waits to be tried again.
func TestAWakeUpReadsTheNewRequests(t *testing.T) {
	s := newStore()
	c := heldClock{waits: make(chan time.Duration, 64), fire: make(chan time.Time)}
	a := newApps(func(context.Context, string) (session.AppReply, error) {
		return session.AppReply{}, errors.New("cannot connect")
	})
	job := newJob(t, deps(s, a, c), sessionappjob.Options{Interval: time.Hour})
	start(t, job)
	receive(t, c.waits)
	s.add(request("ttyd"))
	job.Wake()
	receive(t, a.called)
	for range 3 {
		job.Wake()
		receive(t, c.waits)
	}
	if len(a.called) != 0 {
		t.Errorf("%d more calls before the wait passed", len(a.called))
	}
}

// While the database fails, the dispatcher waits Options.Interval between its reads, also with a
// request that is due.
func TestADatabaseThatDoesNotAnswerIsNotAskedInALoop(t *testing.T) {
	s := newStore()
	s.running = append(s.running, request("a"), request("b"))
	s.fail = func(op string) error {
		if op == "running" {
			return nil
		}
		return ErrDatabase
	}
	c := heldClock{waits: make(chan time.Duration, 1), fire: make(chan time.Time)}
	run(t, deps(s, newApps(succeed), c), sessionappjob.Options{Interval: time.Minute})
	for range 3 {
		if got := receive(t, c.waits); got != time.Minute {
			t.Fatalf("waits %s, want %s", got, time.Minute)
		}
		c.fire <- time.Time{}
	}
}

type lockedBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

// Neither the log of an attempt that is tried again nor that of a failed request holds a value.
func TestNoLogHoldsAValueOfTheRequest(t *testing.T) {
	logs := &lockedBuffer{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	c := &clock{}
	s := newStore()
	s.clock = c
	s.add(request("ttyd"))
	calls := 0
	a := newApps(func(context.Context, string) (session.AppReply, error) {
		if calls++; calls == 2 {
			c.advance(2 * time.Hour)
		}
		return session.AppReply{}, errors.New("cannot connect, sent " + secretValue)
	})
	stop := run(t, deps(s, a, c), sessionappjob.Options{Window: time.Hour, BackoffBase: time.Nanosecond})
	receive(t, s.finished)
	stop()
	text := logs.String()
	if !strings.Contains(text, "tried again") || !strings.Contains(text, "app request failed") {
		t.Fatalf("the logs lack the attempt or the failure: %s", text)
	}
	if strings.Contains(text, secretValue) {
		t.Errorf("a value is in the logs: %s", text)
	}
}
