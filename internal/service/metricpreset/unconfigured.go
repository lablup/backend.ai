package metricpresetservice

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// Unconfigured is the MetricStore of an installation with no metric store: every call is an
// error that says so.
type Unconfigured struct{}

// Instant is an error.
func (Unconfigured) Instant(context.Context, string, time.Time) (metricpreset.Result, error) {
	return metricpreset.Result{}, errNoStore()
}

// Range is an error.
func (Unconfigured) Range(context.Context, string, metricpreset.TimeRange) (metricpreset.Result, error) {
	return metricpreset.Result{}, errNoStore()
}

// errNoStore should answer 503; errcode has no kind for it yet, so it is Internal.
func errNoStore() error {
	return storeDown("the metric store is not configured", nil)
}
