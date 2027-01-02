package revisioncontentjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "revision_content"

// Store reads and completes the revisions.
type Store interface {
	// Incomplete returns at most limit revisions to complete whose id is after after.
	Incomplete(ctx context.Context, after deployment.RevisionID, limit int) ([]deployment.RevisionID, error)
	// Complete writes the content of the revision, unless it is complete or gone. It returns
	// the reason the values of the revision cannot be stored.
	Complete(ctx context.Context, id deployment.RevisionID) (string, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 1m; it is 1s to 24h.
	Interval time.Duration
	// Batch is the number of revisions read at a time. Zero means 100; it is 1 to 1000.
	Batch int
}

const (
	defaultInterval = time.Minute
	minInterval     = time.Second
	maxInterval     = 24 * time.Hour
	defaultBatch    = 100
	maxBatch        = 1000
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	if o.Batch == 0 {
		o.Batch = defaultBatch
	}
	switch {
	case o.Interval < minInterval || o.Interval > maxInterval:
		return Options{}, fmt.Errorf("revision content interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("revision content batch must be 1 to %d: %d", maxBatch, o.Batch)
	}
	return o, nil
}

// Job completes the revisions. Build it with New.
type Job struct {
	store Store
	opts  Options
	clock reconcile.Clock
}

// New returns a Job. opts is checked with Options.Complete.
func New(store Store, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil:
		return nil, errors.New("revision content job: store is required")
	case clock == nil:
		return nil, errors.New("revision content job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, opts: opts, clock: clock}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run completes at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "completing the content of the revisions failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass. It returns the errors of the revisions that failed, joined.
func (j *Job) Once(ctx context.Context) error {
	var after deployment.RevisionID
	var errs []error
	refused := 0
	defer func() {
		if refused > 0 {
			slog.WarnContext(ctx, "revisions cannot be completed; the history of their deployments says why", "count", refused)
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		ids, err := j.store.Incomplete(ctx, after, j.opts.Batch)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, id := range ids {
			after = id
			reason, err := j.store.Complete(ctx, id)
			switch {
			case err != nil:
				errs = append(errs, err)
			case reason != "":
				refused++
				slog.DebugContext(ctx, "a revision cannot be completed", "revision", id.UUID(), "reason", reason)
			}
		}
		if len(ids) < j.opts.Batch {
			return errors.Join(errs...)
		}
	}
}
