package notificationjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "notification"

// Store collects and records the deliveries.
type Store interface {
	// Collect adds the deliveries of the new state changes to the channels of channelTypes and
	// returns how many.
	Collect(ctx context.Context, overlap time.Duration, channelTypes []string) (int, error)
	// Due returns at most limit pending deliveries whose next attempt has come.
	Due(ctx context.Context, limit int) ([]notificationdispatch.Due, error)
	// Succeeded records that the delivery was sent.
	Succeeded(ctx context.Context, ref notificationdispatch.Ref) error
	// Retry records a failed attempt and the time of the next one.
	Retry(ctx context.Context, ref notificationdispatch.Ref, next time.Time, reason string) error
	// Failed records that the delivery is given up.
	Failed(ctx context.Context, ref notificationdispatch.Ref, reason string) error
}

// Sender sends a message to a channel. It is the call to the outside.
type Sender interface {
	// Types are the channel types the sender sends to.
	Types() []string
	// Send sends the message. An error is a failed attempt.
	Send(ctx context.Context, m notificationdispatch.Message) error
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 10s; it is 1s to 1h.
	Interval time.Duration
	// Overlap is how far back a read starts, so a row that committed late is found. Zero means 1m.
	Overlap time.Duration
	// Batch is the number of deliveries a pass sends at most. Zero means 100; it is 1 to 10000.
	Batch int
	// MaxAttempts is the number of attempts before a delivery is failed. Zero means 5.
	MaxAttempts int
	// BackoffBase is the wait after the first failed attempt; it doubles for each next one.
	// Zero means 30s.
	BackoffBase time.Duration
	// BackoffMax is the longest wait. Zero means 1h.
	BackoffMax time.Duration
}

const (
	defaultInterval    = 10 * time.Second
	minInterval        = time.Second
	maxInterval        = time.Hour
	defaultOverlap     = time.Minute
	defaultBatch       = 100
	maxBatch           = 10000
	defaultMaxAttempts = 5
	defaultBackoffBase = 30 * time.Second
	defaultBackoffMax  = time.Hour
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	if o.Overlap == 0 {
		o.Overlap = defaultOverlap
	}
	if o.Batch == 0 {
		o.Batch = defaultBatch
	}
	if o.MaxAttempts == 0 {
		o.MaxAttempts = defaultMaxAttempts
	}
	if o.BackoffBase == 0 {
		o.BackoffBase = defaultBackoffBase
	}
	if o.BackoffMax == 0 {
		o.BackoffMax = defaultBackoffMax
	}
	switch {
	case o.Interval < minInterval || o.Interval > maxInterval:
		return Options{}, fmt.Errorf("notification interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Overlap < 0:
		return Options{}, fmt.Errorf("notification overlap must not be negative: %s", o.Overlap)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("notification batch must be 1 to %d: %d", maxBatch, o.Batch)
	case o.MaxAttempts < 1:
		return Options{}, fmt.Errorf("notification max attempts must be positive: %d", o.MaxAttempts)
	case o.BackoffBase < 0 || o.BackoffMax < o.BackoffBase:
		return Options{}, fmt.Errorf("notification backoff must be 0 to the maximum: %s, %s", o.BackoffBase, o.BackoffMax)
	}
	return o, nil
}

// Deps are what the job calls.
type Deps struct {
	Store    Store
	Sender   Sender
	Renderer notificationdispatch.Renderer
	Clock    reconcile.Clock
}

// Job sends the notifications. Build it with New.
type Job struct {
	store    Store
	sender   Sender
	renderer notificationdispatch.Renderer
	opts     Options
	clock    reconcile.Clock
}

// New returns a Job. opts is checked with Options.Complete.
func New(d Deps, opts Options) (*Job, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("notification job: store is required")
	case d.Sender == nil:
		return nil, errors.New("notification job: sender is required")
	case d.Renderer == nil:
		return nil, errors.New("notification job: renderer is required")
	case d.Clock == nil:
		return nil, errors.New("notification job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: d.Store, sender: d.Sender, renderer: d.Renderer, opts: opts, clock: d.Clock}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run runs a pass at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "notification pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass: collect, then send the due deliveries. The errors of the deliveries are
// joined and do not stop the pass.
func (j *Job) Once(ctx context.Context) error {
	var errs []error
	if _, err := j.store.Collect(ctx, j.opts.Overlap, j.sender.Types()); err != nil {
		errs = append(errs, err)
	}
	due, err := j.store.Due(ctx, j.opts.Batch)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, d := range due {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if err := j.deliver(ctx, d); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// deliver sends one delivery and records the result. It returns the error of the record.
func (j *Job) deliver(ctx context.Context, d notificationdispatch.Due) error {
	if d.Fault != "" {
		return j.giveUp(ctx, d, "the secret does not decrypt", d.Fault)
	}
	if !slices.Contains(j.sender.Types(), d.Channel.Type) {
		return j.giveUp(ctx, d, "no sender for the channel type", fmt.Sprintf("no sender for the channel type %q", d.Channel.Type))
	}
	msg, err := d.Render(j.renderer)
	if err != nil {
		return j.giveUp(ctx, d, "the template does not render", err.Error())
	}
	if err := j.sender.Send(ctx, msg); err != nil {
		return j.failedAttempt(ctx, d, err)
	}
	return j.store.Succeeded(ctx, d.Ref())
}

// giveUp records the delivery as failed and logs the rule and the history row with the cause
// (a fixed text, not the error, which may hold what a receiver answered).
func (j *Job) giveUp(ctx context.Context, d notificationdispatch.Due, cause, reason string) error {
	slog.WarnContext(ctx, "notification delivery failed", "rule", d.RuleID, "history", d.HistoryID, "cause", cause)
	return j.store.Failed(ctx, d.Ref(), reason)
}

func (j *Job) failedAttempt(ctx context.Context, d notificationdispatch.Due, sendErr error) error {
	slog.DebugContext(ctx, "notification attempt failed", "rule", d.RuleID, "history", d.HistoryID, "attempt", d.Attempts+1, "error", sendErr)
	attempts := d.Attempts + 1
	next, again := notificationdispatch.Retry(attempts, j.clock.Now(), notificationdispatch.Backoff{MaxAttempts: j.opts.MaxAttempts, Base: j.opts.BackoffBase, Max: j.opts.BackoffMax})
	if !again {
		return j.giveUp(ctx, d, "the attempts are used up", sendErr.Error())
	}
	return j.store.Retry(ctx, d.Ref(), next, sendErr.Error())
}
