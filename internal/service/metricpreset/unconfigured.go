package metricpresetservice

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// errNoStore is the error of an installation with no metric store. It answers 503.
func errNoStore() error {
	return &storeDownError{inner: unavailable("the metric store is not configured")}
}

func unavailable(msg string) *errcode.Error {
	return errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Unavailable).WithMsg(msg)
}
