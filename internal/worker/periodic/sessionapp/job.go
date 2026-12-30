package sessionappjob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the routine.
const Name = "session_app"

const leftOut = "the reason is left out: it holds a value of the request"

// Store reads and ends the requests.
type Store interface {
	// Claim makes the next pending request running and returns it, false when there is none.
	Claim(ctx context.Context) (session.AppJob, bool, error)
	// Running returns the running requests.
	Running(ctx context.Context) ([]session.AppRequestID, error)
	// Get returns the running request id, false when it is not running.
	Get(ctx context.Context, id session.AppRequestID) (session.AppJob, bool, error)
	// Finish ends the request id while it is running.
	Finish(ctx context.Context, id session.AppRequestID, status session.AppRequestStatus, reason string) error
}

// Apps starts and stops an app in the runtime of an execution environment. An error is to try
// again.
type Apps interface {
	StartApp(ctx context.Context, env *entity.ExecutionEnvironmentID, r session.AppStartRequest) (session.AppReply, error)
	StopApp(ctx context.Context, env *entity.ExecutionEnvironmentID, t session.AppTarget) (session.AppReply, error)
}

// Options tune the routine. Complete fills the defaults and checks them.
type Options struct {
	// Concurrency is the number of requests passed at a time. Zero means 8.
	Concurrency int
	// Window is how long after it became running a request is tried. Zero means 10m.
	Window time.Duration
	// BackoffBase is the wait after the first failed attempt; it doubles for each next one.
	// Zero means 1s.
	BackoffBase time.Duration
	// BackoffMax is the longest wait. Zero means 1m.
	BackoffMax time.Duration
	// Interval is the time between two reads for requests when there is none. Zero means 2s.
	Interval time.Duration
	// Rescan is the time between two reads of the running requests, which finds one whose
	// claim committed after its error. Zero means 1m.
	Rescan time.Duration
}

const (
	defaultConcurrency = 8
	defaultWindow      = 10 * time.Minute
	defaultBackoffBase = time.Second
	defaultBackoffMax  = time.Minute
	defaultInterval    = 2 * time.Second
	defaultRescan      = time.Minute
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	o.Concurrency = cmp.Or(o.Concurrency, defaultConcurrency)
	o.Window = cmp.Or(o.Window, defaultWindow)
	o.BackoffBase = cmp.Or(o.BackoffBase, defaultBackoffBase)
	o.BackoffMax = cmp.Or(o.BackoffMax, defaultBackoffMax)
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.Rescan = cmp.Or(o.Rescan, defaultRescan)
	if o.Concurrency < 0 || o.Window < 0 || o.BackoffBase < 0 || o.BackoffMax < o.BackoffBase || o.Interval < 0 || o.Rescan < 0 {
		return Options{}, fmt.Errorf("session app requests: the options must be positive and the backoff at most its maximum: %+v", o)
	}
	return o, nil
}

// Deps are what the routine calls.
type Deps struct {
	Store Store
	Apps  Apps
	Clock reconcile.Clock
}

// Job passes the requests. Build it with New and run its Parts.
type Job struct {
	store Store
	apps  Apps
	clock reconcile.Clock
	opts  Options

	// ready is sent by a free executor, work hands it a request, changed wakes the
	// dispatcher after an executor is done, and woken after a Wake.
	ready   chan struct{}
	work    chan task
	changed chan struct{}
	woken   chan struct{}

	mu sync.Mutex
	// running holds the running requests this server took.
	running map[session.AppRequestID]*attempts
}

// task is a request handed to an executor, read at readAt.
type task struct {
	job    session.AppJob
	readAt time.Time
}

// attempts is what is known of a running request beyond its row.
type attempts struct {
	// busy means an executor has it.
	busy   bool
	failed int
	next   time.Time
	reason string
	// result is how the request ends, set when its write failed: only the write is done again.
	result *result
}

// result is how a request ends.
type result struct {
	status session.AppRequestStatus
	reason string
}

// New returns a Job. opts is checked with Options.Complete.
func New(d Deps, opts Options) (*Job, error) {
	if d.Store == nil || d.Apps == nil || d.Clock == nil {
		return nil, errors.New("session app requests: store, apps and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{
		store: d.Store, apps: d.Apps, clock: d.Clock, opts: opts,
		ready: make(chan struct{}), work: make(chan task), changed: make(chan struct{}, 1), woken: make(chan struct{}, 1),
		running: map[session.AppRequestID]*attempts{},
	}, nil
}

// Wake makes the dispatcher read the requests now, without waiting for Options.Interval. It
// returns at once, and wake-ups that arrive during a read merge into one. A request waiting for
// its next attempt still waits.
func (j *Job) Wake() {
	select {
	case j.woken <- struct{}{}:
	default:
	}
}

// Part is one loop of the Job. It returns nil when its context ends.
type Part interface {
	Name() string
	Run(ctx context.Context) error
}

// Parts returns the dispatcher and the executors, which run together.
func (j *Job) Parts() []Part {
	parts := []Part{&dispatcher{j: j}}
	for range j.opts.Concurrency {
		parts = append(parts, executor{j: j})
	}
	return parts
}

// dispatcher takes a request for each free executor.
type dispatcher struct {
	j *Job
	// recovered means the running requests of the database are known as of readAt.
	recovered bool
	readAt    time.Time
	// retryFirst alternates which of the pending and the waiting requests is taken first, so
	// neither holds back the other.
	retryFirst bool
}

func (*dispatcher) Name() string { return Name + " dispatcher" }

// Run hands out requests until ctx ends. What an earlier run knew is forgotten.
func (d *dispatcher) Run(ctx context.Context) error {
	d.recovered = false
	d.j.reset()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-d.j.ready:
		}
		d.hand(ctx)
	}
}

// hand waits for a request and gives it to a free executor.
func (d *dispatcher) hand(ctx context.Context) {
	for ctx.Err() == nil {
		t, found, err := d.next(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "take an app request failed", "error", err)
		}
		if found {
			select {
			case d.j.work <- t:
			case <-ctx.Done():
			}
			return
		}
		wait, woken := d.j.pause(), d.j.woken
		if err != nil {
			// A database that does not answer is not asked in a loop.
			wait, woken = d.j.opts.Interval, nil
		}
		select {
		case <-ctx.Done():
		case <-woken:
		case <-d.j.changed:
		case <-d.j.clock.After(wait):
		}
	}
}

// next takes a pending request or a waiting one whose time has come.
func (d *dispatcher) next(ctx context.Context) (task, bool, error) {
	// A request that finished during the read is adopted again, and dropped when Get does not
	// find it running.
	if now := d.j.clock.Now(); !d.recovered || now.Sub(d.readAt) >= d.j.opts.Rescan {
		ids, err := d.j.store.Running(ctx)
		if err != nil {
			return task{}, false, err
		}
		d.j.adopt(ids)
		d.recovered, d.readAt = true, now
	}
	d.retryFirst = !d.retryFirst
	first, second := d.pending, d.waiting
	if d.retryFirst {
		first, second = d.waiting, d.pending
	}
	if t, found, err := first(ctx); found || err != nil {
		return t, found, err
	}
	return second(ctx)
}

func (d *dispatcher) pending(ctx context.Context) (task, bool, error) {
	job, found, err := d.j.store.Claim(ctx)
	if err != nil {
		// The commit may have happened: read the running requests again.
		d.recovered = false
		return task{}, false, err
	}
	if !found {
		return task{}, false, nil
	}
	d.j.hold(job.ID)
	return task{job: job, readAt: d.j.clock.Now()}, true, nil
}

func (d *dispatcher) waiting(ctx context.Context) (task, bool, error) {
	for {
		id, due := d.j.takeDue()
		if !due {
			return task{}, false, nil
		}
		job, found, err := d.j.store.Get(ctx, id)
		if err != nil {
			d.j.retryLater(id, "")
			return task{}, false, err
		}
		if found {
			return task{job: job, readAt: d.j.clock.Now()}, true, nil
		}
		d.j.forget(id)
	}
}

// executor passes one request at a time.
type executor struct{ j *Job }

func (executor) Name() string { return Name + " executor" }

func (e executor) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case e.j.ready <- struct{}{}:
		}
		select {
		case <-ctx.Done():
			return nil
		case t := <-e.j.work:
			e.j.pass(ctx, t)
		}
		select {
		case e.j.changed <- struct{}{}:
		default:
		}
	}
}

// pass calls the kernel for the request and ends it or leaves it to be tried again.
func (j *Job) pass(ctx context.Context, t task) {
	if r, decided := j.result(t.job.ID); decided {
		j.finish(ctx, t.job, r.status, r.reason)
		return
	}
	if reason := t.job.Refusal(); reason != "" {
		j.finish(ctx, t.job, session.AppRequestFailed, reason)
		return
	}
	if t.job.Running >= j.opts.Window {
		reason := cmp.Or(j.lastReason(t.job.ID), fmt.Sprintf("the request was not finished within %s", j.opts.Window))
		j.finish(ctx, t.job, session.AppRequestFailed, reason)
		return
	}
	reply, err := j.call(ctx, t.job)
	// The lease may be lost: another server handles the request.
	if ctx.Err() != nil {
		return
	}
	switch {
	case err != nil:
		reason := clean(err.Error(), t.job.Values())
		if t.job.Running+j.clock.Now().Sub(t.readAt) >= j.opts.Window {
			j.finish(ctx, t.job, session.AppRequestFailed, reason)
			return
		}
		slog.DebugContext(ctx, "app request is tried again", "request", t.job.ID, "kernel", t.job.KernelID, "reason", reason)
		j.retryLater(t.job.ID, reason)
	case reply.Rejected || reply.Failed:
		reason := cmp.Or(reply.Reason, "the kernel gave no reason")
		j.finish(ctx, t.job, session.AppRequestFailed, clean(reason, t.job.Values()))
	default:
		j.finish(ctx, t.job, session.AppRequestSucceeded, "")
	}
}

func (j *Job) call(ctx context.Context, job session.AppJob) (session.AppReply, error) {
	target := session.AppTarget{Kernel: job.KernelID, SessionID: job.SessionID, AppName: job.AppName}
	if job.Operation == session.AppStop {
		return j.apps.StopApp(ctx, job.EnvironmentID, target)
	}
	return j.apps.StartApp(ctx, job.EnvironmentID, session.AppStartRequest{AppTarget: target, Arguments: job.Arguments, Environ: job.Environ})
}

// finish ends the request. A failed write keeps the result and is tried again without a call.
func (j *Job) finish(ctx context.Context, job session.AppJob, status session.AppRequestStatus, reason string) {
	if err := j.store.Finish(ctx, job.ID, status, reason); err != nil {
		slog.ErrorContext(ctx, "end an app request failed", "request", job.ID, "error", err)
		j.decide(job.ID, result{status: status, reason: reason})
		j.retryLater(job.ID, reason)
		return
	}
	if status == session.AppRequestFailed {
		slog.InfoContext(ctx, "app request failed", "request", job.ID, "kernel", job.KernelID, "reason", reason)
	}
	j.forget(job.ID)
}

// clean is reason as the database takes it: valid text of at most session.MaxAppErrorSize
// characters that holds no value of the request.
func clean(reason string, values []string) string {
	// The characters removed here may be what split a value, so both texts are checked.
	stored := strings.ReplaceAll(strings.ToValidUTF8(reason, ""), "\x00", "")
	for _, v := range values {
		if session.HoldsAppValue(reason, v) || session.HoldsAppValue(stored, v) {
			return leftOut
		}
	}
	reason = stored
	if utf8.RuneCountInString(reason) > session.MaxAppErrorSize {
		reason = string([]rune(reason)[:session.MaxAppErrorSize])
	}
	return reason
}

func (j *Job) reset() {
	j.mu.Lock()
	defer j.mu.Unlock()
	clear(j.running)
}

// adopt takes the running requests not held yet, to be passed at once.
func (j *Job) adopt(ids []session.AppRequestID) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, id := range ids {
		if _, known := j.running[id]; !known {
			j.running[id] = &attempts{next: j.clock.Now()}
		}
	}
}

// hold records a request an executor gets.
func (j *Job) hold(id session.AppRequestID) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.running[id] = &attempts{busy: true}
}

// takeDue holds the waiting request whose time came first.
func (j *Job) takeDue() (session.AppRequestID, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var id session.AppRequestID
	var due *attempts
	now := j.clock.Now()
	for i, a := range j.running {
		if !a.busy && !a.next.After(now) && (due == nil || a.next.Before(due.next)) {
			id, due = i, a
		}
	}
	if due == nil {
		return id, false
	}
	due.busy = true
	return id, true
}

// pause is the time until the next read: Options.Interval, or less for a waiting request.
func (j *Job) pause() time.Duration {
	j.mu.Lock()
	defer j.mu.Unlock()
	pause := j.opts.Interval
	now := j.clock.Now()
	for _, a := range j.running {
		if !a.busy {
			pause = min(pause, a.next.Sub(now))
		}
	}
	return pause
}

// retryLater frees the request and sets the time of its next attempt. An empty reason keeps
// the last one.
func (j *Job) retryLater(id session.AppRequestID, reason string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	a := j.running[id]
	if a == nil {
		return
	}
	wait := j.opts.BackoffBase
	for range a.failed {
		if wait = min(2*wait, j.opts.BackoffMax); wait == j.opts.BackoffMax {
			break
		}
	}
	a.busy, a.failed, a.next = false, a.failed+1, j.clock.Now().Add(wait)
	a.reason = cmp.Or(reason, a.reason)
}

// decide keeps the result of the request until it is written.
func (j *Job) decide(id session.AppRequestID, r result) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if a := j.running[id]; a != nil {
		a.result = &r
	}
}

func (j *Job) result(id session.AppRequestID) (result, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if a := j.running[id]; a != nil && a.result != nil {
		return *a.result, true
	}
	return result{}, false
}

func (j *Job) lastReason(id session.AppRequestID) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if a := j.running[id]; a != nil {
		return a.reason
	}
	return ""
}

func (j *Job) forget(id session.AppRequestID) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.running, id)
}
