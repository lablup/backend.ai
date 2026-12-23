// Package metricpresettest holds the fakes the tests of the metric preset service use.
package metricpresettest

import (
	"context"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"
)

// Call is one call the Fake got.
type Call struct {
	Expr  string
	At    time.Time
	Range *metric.TimeRange
}

// Fake is a MetricStore that keeps the queries it got and answers Result, or Err when it is
// set. Its zero value answers an empty successful result.
type Fake struct {
	Result metric.Result
	Err    error

	mu    sync.Mutex
	calls []Call
}

// Instant keeps the query and answers.
func (f *Fake) Instant(_ context.Context, expr string, at time.Time) (metric.Result, error) {
	return f.answer(Call{Expr: expr, At: at})
}

// Range keeps the query and answers.
func (f *Fake) Range(_ context.Context, expr string, r metric.TimeRange) (metric.Result, error) {
	return f.answer(Call{Expr: expr, Range: &r})
}

func (f *Fake) answer(c Call) (metric.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	return f.Result, f.Err
}

// Calls returns the queries the Fake got, in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}
