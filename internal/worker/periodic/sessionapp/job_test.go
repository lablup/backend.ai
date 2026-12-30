package sessionappjob_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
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

func (s *store) add(jobs ...session.AppJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, jobs...)
}

func (s *store) Claim(context.Context) (session.AppJob, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, p := range s.pending {
		if slices.ContainsFunc(s.running, func(r session.AppJob) bool { return r.AppName == p.AppName }) {
			continue
		}
		s.pending = slices.Delete(s.pending, i, i+1)
		s.running = append(s.running, p)
		if s.clock != nil {
			s.since[p.ID] = s.clock.Now()
		}
		return p, true, nil
	}
	return session.AppJob{}, false, nil
}

func (s *store) Running(context.Context) ([]session.AppRequestID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []session.AppRequestID
	for _, r := range s.running {
		ids = append(ids, r.ID)
	}
	return ids, nil
}

func (s *store) Get(_ context.Context, id session.AppRequestID) (session.AppJob, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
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

func deps(s *store, a *apps, c *clock) sessionappjob.Deps {
	return sessionappjob.Deps{Store: s, Apps: a, Clock: c}
}

// run runs the parts of a job until the returned stop is called or the test ends.
func run(t *testing.T, d sessionappjob.Deps, o sessionappjob.Options) (stop func()) {
	t.Helper()
	job, err := sessionappjob.New(d, o)
	if err != nil {
		t.Fatal(err)
	}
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
		"success":                {status: session.AppRequestSucceeded},
		"the app failed":         {reply: session.AppReply{Failed: true, Reason: "no port"}, status: session.AppRequestFailed, reason: "no port"},
		"rejected":               {reply: session.AppReply{Rejected: true, Code: session.AppCodeBadAnswer, Reason: "the answer of the kernel is too large"}, status: session.AppRequestFailed, reason: "the answer of the kernel is too large"},
		"a reason with a value":  {reply: session.AppReply{Failed: true, Reason: "bad s3cr3t-\nvalue"}, status: session.AppRequestFailed, reason: "the reason is left out: it holds a value of the request"},
		"a reason over the size": {reply: session.AppReply{Failed: true, Reason: long}, status: session.AppRequestFailed, reason: long[:session.MaxAppErrorSize]},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore()
			s.add(request("ttyd"))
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
