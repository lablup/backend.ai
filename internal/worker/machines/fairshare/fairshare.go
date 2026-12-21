package fairsharemachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const (
	// ObserveName is the lease name of the observation.
	ObserveName = "fair-share-observe"
	// CalculateName is the lease name of the calculation.
	CalculateName = "fair-share-calculate"

	// DefaultObserveInterval is the time between two passes of the observation.
	DefaultObserveInterval = time.Minute
	// DefaultCalculateInterval is the time between two rounds of the calculation.
	DefaultCalculateInterval = 5 * time.Minute
	// DefaultBatch is the number of kernels of one pass of the observation, per kind.
	DefaultBatch = 500

	minInterval = 10 * time.Second
	maxInterval = 24 * time.Hour
)

// Options is the period and the batch size of a job.
type Options struct {
	Interval time.Duration
	// Batch is the number of kernels one observation pass takes. The calculation does not use it.
	Batch int
}

// CompleteObserve fills the interval (zero means DefaultObserveInterval) and the batch (zero means
// DefaultBatch) of the observation and checks them. The interval is 10s to 24h.
func (o Options) CompleteObserve() (Options, error) {
	o.Interval = cmp.Or(o.Interval, DefaultObserveInterval)
	o.Batch = cmp.Or(o.Batch, DefaultBatch)
	return o.checked(true)
}

// CompleteCalculate fills the interval (zero means DefaultCalculateInterval) of the calculation and
// checks it. The interval is 10s to 24h.
func (o Options) CompleteCalculate() (Options, error) {
	o.Interval = cmp.Or(o.Interval, DefaultCalculateInterval)
	return o.checked(false)
}

func (o Options) checked(batch bool) (Options, error) {
	if o.Interval < minInterval || o.Interval > maxInterval {
		return Options{}, fmt.Errorf("the interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	}
	if err := o.validate(batch); err != nil {
		return Options{}, err
	}
	return o, nil
}

func (o Options) validate(batch bool) error {
	switch {
	case o.Interval <= 0:
		return fmt.Errorf("the interval must be positive: %s", o.Interval)
	case batch && o.Batch <= 0:
		return fmt.Errorf("the batch must be positive: %d", o.Batch)
	}
	return nil
}

// ObserveStore is the observation of `store/worker/fairshare`.
type ObserveStore interface {
	Observe(ctx context.Context, now time.Time, limit int) (fairshare.Observation, error)
}

// CalculateStore is the calculation of `store/worker/fairshare`.
type CalculateStore interface {
	ResourceGroups(ctx context.Context) ([]entity.ResourceGroupID, error)
	Calculate(ctx context.Context, id entity.ResourceGroupID, now time.Time) error
}

// Observer is the routine of the observation. Build it with NewObserver.
type Observer struct {
	store ObserveStore
	clock reconcile.Clock
	opts  Options
}

// NewObserver returns the observation on store.
func NewObserver(store ObserveStore, clock reconcile.Clock, opts Options) (*Observer, error) {
	if store == nil || clock == nil {
		return nil, errors.New("fair share observer: store and clock are required")
	}
	if err := opts.validate(true); err != nil {
		return nil, fmt.Errorf("fair share observer: %w", err)
	}
	return &Observer{store: store, clock: clock, opts: opts}, nil
}

// Name names the routine.
func (o *Observer) Name() string { return ObserveName }

// Run observes until ctx ends. It returns nil.
func (o *Observer) Run(ctx context.Context) error {
	for {
		again := o.pass(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if again {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-o.clock.After(o.opts.Interval):
		}
	}
}

// pass runs one observation and reports whether it filled the batch, so more kernels wait.
func (o *Observer) pass(ctx context.Context) bool {
	res, err := o.store.Observe(ctx, o.clock.Now(), o.opts.Batch)
	if err != nil {
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "fair share observation failed", "error", err)
		}
		return false
	}
	slog.DebugContext(ctx, "fair share observation", "kernels", res.Kernels, "resource_groups", len(res.ResourceGroups))
	return res.Kernels >= o.opts.Batch
}

// Calculator is the routine of the calculation. Build it with NewCalculator.
type Calculator struct {
	store CalculateStore
	clock reconcile.Clock
	opts  Options
}

// NewCalculator returns the calculation on store.
func NewCalculator(store CalculateStore, clock reconcile.Clock, opts Options) (*Calculator, error) {
	if store == nil || clock == nil {
		return nil, errors.New("fair share calculator: store and clock are required")
	}
	if err := opts.validate(false); err != nil {
		return nil, fmt.Errorf("fair share calculator: %w", err)
	}
	return &Calculator{store: store, clock: clock, opts: opts}, nil
}

// Name names the routine.
func (c *Calculator) Name() string { return CalculateName }

// Run calculates until ctx ends. It returns nil.
func (c *Calculator) Run(ctx context.Context) error {
	for {
		c.round(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-c.clock.After(c.opts.Interval):
		}
	}
}

// round calculates every resource group at the time of the round.
func (c *Calculator) round(ctx context.Context) {
	ids, err := c.store.ResourceGroups(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.ErrorContext(ctx, "fair share calculation failed to list the resource groups", "error", err)
		}
		return
	}
	now := c.clock.Now()
	slog.DebugContext(ctx, "fair share calculation", "resource_groups", len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := c.store.Calculate(ctx, id, now); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "fair share calculation failed", "resource_group", id.String(), "error", err)
		}
	}
}
