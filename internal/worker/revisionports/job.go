package revisionportsjob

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
const Name = "revision_ports"

// Store reads and fills the revisions.
type Store interface {
	// Portless returns at most limit model revisions with no port whose id is after after.
	Portless(ctx context.Context, after deployment.RevisionID, limit int) ([]deployment.PortlessRevision, error)
	// Fill writes what the revision serves, unless it has ports. It reports whether it wrote.
	Fill(ctx context.Context, id deployment.RevisionID, serving deployment.Serving) (bool, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 10m; it is 1m to 24h.
	Interval time.Duration
	// Batch is the number of revisions read at a time. Zero means 100; it is 1 to 1000.
	Batch int
}

const (
	defaultInterval = 10 * time.Minute
	minInterval     = time.Minute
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
		return Options{}, fmt.Errorf("revision ports interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("revision ports batch must be 1 to %d: %d", maxBatch, o.Batch)
	}
	return o, nil
}

// Job fills the ports of the revisions. Build it with New.
type Job struct {
	store Store
	opts  Options
	clock reconcile.Clock
}

// New returns a Job. opts is checked with Options.Complete.
func New(store Store, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil:
		return nil, errors.New("revision ports job: store is required")
	case clock == nil:
		return nil, errors.New("revision ports job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, opts: opts, clock: clock}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run fills at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "filling the ports of the revisions failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass. It returns the revisions that could not be read or written, joined; a
// failed revision does not stop the pass.
func (j *Job) Once(ctx context.Context) error {
	var after deployment.RevisionID
	var errs []error
	invalid := 0
	defer func() {
		if invalid > 0 {
			slog.WarnContext(ctx, "model revisions have a model definition that is not valid", "count", invalid)
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		revisions, err := j.store.Portless(ctx, after, j.opts.Batch)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, r := range revisions {
			after = r.ID
			serving, ok, err := j.serving(r)
			switch {
			case err != nil:
				invalid++
				slog.DebugContext(ctx, "the model definition of a revision is not valid", "revision", r.ID.UUID(), "error", err)
			case ok:
				if _, err := j.store.Fill(ctx, r.ID, serving); err != nil {
					errs = append(errs, err)
				}
			}
		}
		if len(revisions) < j.opts.Batch {
			return errors.Join(errs...)
		}
	}
}

// serving reads what the revision serves; ok is false for one the database has no port for.
func (j *Job) serving(r deployment.PortlessRevision) (serving deployment.Serving, ok bool, err error) {
	layers, ok := r.Layers()
	if !ok {
		return deployment.Serving{}, false, nil
	}
	serving, err = deployment.ServingOf(layers...)
	return serving, len(serving.Ports) > 0, err
}
