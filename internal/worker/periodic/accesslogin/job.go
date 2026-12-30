package accessloginjob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "ingress_access_login"

const (
	defaultInterval = time.Minute
	defaultBatch    = 1000
	defaultGrace    = time.Minute
)

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 1m.
	Interval time.Duration
	// Batch is the most rows of one statement. Default 1000.
	Batch int
	// SessionIdleLimit is how long a login session may go unused before it has ended. It is that
	// of the API server and is not shorter than it. Default login.DefaultSessionIdleLimit.
	SessionIdleLimit time.Duration
	// ExpiryGrace is how long after its expiry, or its idle limit, a login is still kept. The
	// server that sets those times has its own clock, so it covers how far the two differ.
	// Default 1m.
	ExpiryGrace time.Duration
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.Batch < 0 || o.SessionIdleLimit < 0 || o.ExpiryGrace < 0 {
		return Options{}, fmt.Errorf("access login options must not be negative: %+v", o)
	}
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.Batch = cmp.Or(o.Batch, defaultBatch)
	o.SessionIdleLimit = cmp.Or(o.SessionIdleLimit, login.DefaultSessionIdleLimit)
	o.ExpiryGrace = cmp.Or(o.ExpiryGrace, defaultGrace)
	return o, nil
}

// Store deletes the logins; `store/worker/accesslogin` implements it.
type Store interface {
	DeleteExpiredCodes(ctx context.Context, expiredBy time.Time, limit int) (int, error)
	SweepEndedSessionLogins(ctx context.Context, in ingressfrontend.LoginSweep) (ingressfrontend.SweptLogins, error)
}

// Deps are what the job is built from.
type Deps struct {
	Store Store
	Clock reconcile.Clock
}

// Job deletes the logins. Build it with New.
type Job struct {
	deps Deps
	opts Options
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Clock == nil {
		return nil, errors.New("access login job: store and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "ended access logins" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "delete the ended access logins failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.deps.Clock.After(j.opts.Interval):
		}
	}
}

// Once makes one pass.
func (j *Job) Once(ctx context.Context) error {
	expiredBy := j.deps.Clock.Now().Add(-j.opts.ExpiryGrace)
	for ctx.Err() == nil {
		n, err := j.deps.Store.DeleteExpiredCodes(ctx, expiredBy, j.opts.Batch)
		if err != nil {
			return err
		}
		if n < j.opts.Batch {
			break
		}
	}
	sweep := ingressfrontend.LoginSweep{
		ExpiredBy: expiredBy, IdleBefore: expiredBy.Add(-j.opts.SessionIdleLimit), Limit: j.opts.Batch,
	}
	for ctx.Err() == nil {
		got, err := j.deps.Store.SweepEndedSessionLogins(ctx, sweep)
		if err != nil {
			return err
		}
		if got.Read < j.opts.Batch {
			return nil
		}
		sweep.After = got.Last
	}
	return nil
}
