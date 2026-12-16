package retentionjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/domain/retentionsweep"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "retention"

// Store reads the policies and deletes the records.
type Store interface {
	// Enabled returns the enabled policies, the least recently swept first.
	Enabled(ctx context.Context) ([]retentionpolicy.Policy, error)
	// Delete deletes at most limit rows of each table of the category of the policy that are
	// past its period.
	Delete(ctx context.Context, p retentionpolicy.Policy, limit int) (retentionsweep.Result, error)
	// MarkSwept records that the category of the policy was swept to the end.
	MarkSwept(ctx context.Context, id entity.RetentionPolicyID) error
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 1h; it is 1m to 24h.
	Interval time.Duration
	// Batch is the number of rows a delete takes at most. Zero means 1000; it is 100 to 100000.
	Batch int
	// MaxRows is the number of rows a pass deletes at most. Zero means no limit.
	MaxRows int
}

const (
	defaultInterval = time.Hour
	minInterval     = time.Minute
	maxInterval     = 24 * time.Hour
	defaultBatch    = 1000
	minBatch        = 100
	maxBatch        = 100000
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
		return Options{}, fmt.Errorf("retention interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < minBatch || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("retention batch must be %d to %d: %d", minBatch, maxBatch, o.Batch)
	case o.MaxRows < 0:
		return Options{}, fmt.Errorf("retention max rows must not be negative: %d", o.MaxRows)
	}
	return o, nil
}

// Job is the retention sweep. Build it with New.
type Job struct {
	store Store
	opts  Options
	clock reconcile.Clock
}

// New returns a Job. opts is checked with Options.Complete.
func New(store Store, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil:
		return nil, errors.New("retention job: store is required")
	case clock == nil:
		return nil, errors.New("retention job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, opts: opts, clock: clock}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run sweeps at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "retention sweep failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass. It returns the policies that could not be read or the categories that
// failed, joined; a failed category does not stop the pass.
func (j *Job) Once(ctx context.Context) error {
	policies, err := j.store.Enabled(ctx)
	if err != nil {
		return err
	}
	remaining := j.opts.MaxRows
	var errs []error
	for _, p := range policies {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		deleted, err := j.sweep(ctx, p, remaining)
		if j.opts.MaxRows > 0 {
			remaining -= deleted
		}
		if err != nil {
			slog.ErrorContext(ctx, "retention sweep of a category failed", "category", p.Category, "error", err)
			errs = append(errs, err)
		}
		if j.opts.MaxRows > 0 && remaining <= 0 {
			break
		}
	}
	return errors.Join(errs...)
}

// sweep deletes the records of the category of p until none is left or limit rows are
// deleted (zero is no limit). It records the sweep when the category is deleted whole and
// none is left. It returns the number of rows deleted.
func (j *Job) sweep(ctx context.Context, p retentionpolicy.Policy, limit int) (int, error) {
	total := 0
	for {
		size := j.opts.Batch
		if limit > 0 {
			size = min(size, limit-total)
		}
		res, err := j.store.Delete(ctx, p, size)
		total += res.Deleted
		if err != nil {
			return total, err
		}
		if !res.Supported {
			return total, nil
		}
		if !res.More {
			if res.Complete {
				return total, j.store.MarkSwept(ctx, p.ID)
			}
			return total, nil
		}
		// Rows are left but none could be deleted now (another transaction holds them).
		if res.Deleted == 0 || (limit > 0 && total >= limit) {
			return total, nil
		}
		if err := ctx.Err(); err != nil {
			return total, err
		}
	}
}
