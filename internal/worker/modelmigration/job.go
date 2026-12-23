package modelmigrationjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "model_migration"

// Store lists and migrates the model deployments.
type Store interface {
	// Unmigrated returns at most limit deployments to migrate whose id is after after.
	Unmigrated(ctx context.Context, after entity.DeploymentID, limit int) ([]entity.DeploymentID, error)
	// Migrate migrates the deployment. It reports whether it did.
	Migrate(ctx context.Context, id entity.DeploymentID) (bool, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 10m; it is 1m to 24h.
	Interval time.Duration
	// Batch is the number of deployments listed at a time. Zero means 100; it is 1 to 1000.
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
		return Options{}, fmt.Errorf("model migration interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("model migration batch must be 1 to %d: %d", maxBatch, o.Batch)
	}
	return o, nil
}

// Job migrates the model deployments. Build it with New.
type Job struct {
	store Store
	opts  Options
	clock reconcile.Clock
}

// New returns a Job. opts is checked with Options.Complete.
func New(store Store, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil:
		return nil, errors.New("model migration job: store is required")
	case clock == nil:
		return nil, errors.New("model migration job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, opts: opts, clock: clock}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run migrates at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "migrating the model deployments failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass. It returns the failures, joined; a deployment that fails does not stop the
// pass.
func (j *Job) Once(ctx context.Context) error {
	var after entity.DeploymentID
	var errs []error
	migrated := 0
	defer func() {
		if migrated > 0 {
			slog.InfoContext(ctx, "model deployments migrated", "count", migrated)
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		ids, err := j.store.Unmigrated(ctx, after, j.opts.Batch)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, id := range ids {
			after = id
			done, err := j.store.Migrate(ctx, id)
			if err != nil {
				errs = append(errs, err)
			}
			if done {
				migrated++
			}
		}
		if len(ids) < j.opts.Batch {
			return errors.Join(errs...)
		}
	}
}
