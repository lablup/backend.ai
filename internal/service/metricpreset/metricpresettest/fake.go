// Package metricpresettest holds the fakes the tests of the metric preset service use.
package metricpresettest

import (
	"context"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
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

// Store is a service Store that answers the presets it holds and keeps what it was asked to
// decide. Refuse is the error of every decision when it is set.
type Store struct {
	Presets map[entity.MetricPresetID]metricpreset.MetricPreset
	Refuse  error

	mu         sync.Mutex
	authorized []metricpreset.Access
	previews   int
}

// Preset answers the preset, or NotFound.
func (s *Store) Preset(_ context.Context, id entity.MetricPresetID) (metricpreset.MetricPreset, error) {
	p, ok := s.Presets[id]
	if !ok {
		return metricpreset.MetricPreset{}, errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.NotFound)
	}
	return p, nil
}

// Authorize keeps the access and answers Refuse.
func (s *Store) Authorize(_ context.Context, _ metricpreset.MetricPreset, a metricpreset.Access) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.authorized = append(s.authorized, a)
	return s.Refuse
}

// AuthorizePreview counts the decision and answers Refuse.
func (s *Store) AuthorizePreview(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.previews++
	return s.Refuse
}

// Authorized returns the accesses Authorize decided, in order.
func (s *Store) Authorized() []metricpreset.Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]metricpreset.Access(nil), s.authorized...)
}

// Previews returns how many times AuthorizePreview ran.
func (s *Store) Previews() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.previews
}
