package metricpresetservice

import (
	"context"
	"errors"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// DefaultWindow is the time window of a run when neither the request nor the preset has one.
const DefaultWindow = "5m"

// Store is what the service asks the database. The store of the metric preset implements it.
type Store interface {
	// Preset reads a preset to start a run, with no decision. It is NotFound for a preset that
	// does not exist.
	Preset(ctx context.Context, id entity.MetricPresetID) (metricpreset.MetricPreset, error)
	// Authorize decides the run of the preset for the acting user. A refusal is Forbidden.
	Authorize(ctx context.Context, p metricpreset.MetricPreset, a metricpreset.Access) error
	// AuthorizePreview decides the run of a template that is not stored.
	AuthorizePreview(ctx context.Context) error
}

// MetricStore is the store of the metrics: a system with a Prometheus query API. A call holds
// no database connection.
type MetricStore interface {
	// Instant runs the query at one time.
	Instant(ctx context.Context, expr string, at time.Time) (metricpreset.Result, error)
	// Range runs the query over a range.
	Range(ctx context.Context, expr string, r metricpreset.TimeRange) (metricpreset.Result, error)
}

// Clock tells the time of a query at one time.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// Deps are the objects the service calls.
type Deps struct {
	Store   Store
	Metrics MetricStore
}

// Options are the settings of the service.
type Options struct {
	// DefaultWindow is the time window of a run that has none. Empty means DefaultWindow.
	DefaultWindow string
	// Clock tells the time of a query at one time. Nil means the system clock.
	Clock Clock
}

// Service runs the metric presets. Build it with New.
type Service struct {
	store   Store
	metrics MetricStore
	clock   Clock
	window  string
}

// New returns the Service.
func New(d Deps, o Options) (*Service, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("metric preset service: Store is required")
	case d.Metrics == nil:
		return nil, errors.New("metric preset service: Metrics is required")
	}
	if o.DefaultWindow == "" {
		o.DefaultWindow = DefaultWindow
	}
	if o.Clock == nil {
		o.Clock = systemClock{}
	}
	return &Service{store: d.Store, metrics: d.Metrics, clock: o.Clock, window: o.DefaultWindow}, nil
}

// ScopedExecute runs the preset for one scope. The acting user needs what the target type of the
// preset and the kind of the scope ask (metricpreset.MetricPreset.ScopedAccess), and every series
// condition of the query gets the label of the scope. A preset with no target type and a pair the
// preset does not serve are InvalidInput.
func (s *Service) ScopedExecute(ctx context.Context, id entity.MetricPresetID, scope metricpreset.Scope, in metricpreset.ExecuteInput) (metricpreset.Result, error) {
	p, err := s.store.Preset(ctx, id)
	if err != nil {
		return metricpreset.Result{}, err
	}
	a, err := p.ScopedAccess(scope)
	if err != nil {
		return metricpreset.Result{}, err
	}
	if err := s.store.Authorize(ctx, p, a); err != nil {
		return metricpreset.Result{}, err
	}
	pl, err := p.PlanRun(a, in, s.window)
	if err != nil {
		return metricpreset.Result{}, err
	}
	return s.run(ctx, pl)
}

// AdminExecute runs the preset over the whole system: the result holds the series of every user.
func (s *Service) AdminExecute(ctx context.Context, id entity.MetricPresetID, in metricpreset.ExecuteInput) (metricpreset.Result, error) {
	p, err := s.store.Preset(ctx, id)
	if err != nil {
		return metricpreset.Result{}, err
	}
	a := p.GlobalAccess()
	if err := s.store.Authorize(ctx, p, a); err != nil {
		return metricpreset.Result{}, err
	}
	pl, err := p.PlanRun(a, in, s.window)
	if err != nil {
		return metricpreset.Result{}, err
	}
	return s.run(ctx, pl)
}

// AdminPreview runs a template that is not stored over the whole system.
func (s *Service) AdminPreview(ctx context.Context, in metricpreset.PreviewInput) (metricpreset.Result, error) {
	if err := s.store.AuthorizePreview(ctx); err != nil {
		return metricpreset.Result{}, err
	}
	pl, err := metricpreset.PlanPreview(metricpreset.PreviewAccess(), in, s.window)
	if err != nil {
		return metricpreset.Result{}, err
	}
	return s.run(ctx, pl)
}

// run adds the conditions to the query and calls the metric store with the parsed query.
func (s *Service) run(ctx context.Context, pl metricpreset.Plan) (metricpreset.Result, error) {
	expr, err := Restrict(pl.Expr, pl.Matchers)
	if err != nil {
		return metricpreset.Result{}, err
	}
	if pl.Range != nil {
		return s.metrics.Range(ctx, expr, *pl.Range)
	}
	return s.metrics.Instant(ctx, expr, s.clock.Now())
}

// invalid is the error of a query that cannot run.
func invalid(msg string) error {
	return errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.InvalidInput).WithMsg(msg)
}

// upstream is the error of a metric store that failed or did not answer. It should answer 502;
// errcode has no kind for it yet, so it is Internal.
func upstream(msg string, cause error) error {
	return newUpstream(msg, cause)
}

func newUpstream(msg string, cause error) *errcode.Error {
	return errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.Internal).WithMsg(msg).Wrap(cause)
}

// storeDownError is an upstream error that says the metric store cannot be reached or is failing
// itself: no request, no answer, a 5xx other than 503, or no store configured. Any other
// upstream error is the failure of one query. It unwraps to the errcode.Error, so the API
// answers it as it does an upstream error.
type storeDownError struct{ inner *errcode.Error }

func (e *storeDownError) Error() string { return e.inner.Error() }

func (e *storeDownError) Unwrap() error { return e.inner }

// storeDown is the error of a metric store that cannot be reached or is failing itself.
func storeDown(msg string, cause error) error {
	return &storeDownError{inner: newUpstream(msg, cause)}
}
