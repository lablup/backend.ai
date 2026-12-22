package sessionmetricservice

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

// The defaults of Options.
const (
	DefaultMaxSessions = 200
	// DefaultMaxScannedSessions bounds the decisions of one query.
	DefaultMaxScannedSessions = 10000
	// DefaultMaxRewrittenBytes is the default of -search.maxQueryLen of VictoriaMetrics.
	DefaultMaxRewrittenBytes = 16 << 10
	DefaultMaxQueryBytes     = 8 << 10
	DefaultMaxTimeRange      = 90 * 24 * time.Hour
	DefaultMaxLookback       = 31 * 24 * time.Hour
	DefaultMaxResponseBytes  = 8 << 20
	DefaultMaxConcurrent     = 5
	DefaultTimeout           = 30 * time.Second
)

// Store is what the service asks the database. The store of the session metrics implements it.
type Store interface {
	// Authorize decides the query for the acting user and chooses its data source.
	Authorize(ctx context.Context, req sessionmetric.Request) (sessionmetric.Grant, error)
}

// Sources reads the data source Authorize chose. The data source store implements it.
type Sources interface {
	// Connection returns the data source of id with its secret, and false when there is none; an
	// error with true is a secret that cannot be read.
	Connection(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, bool, error)
}

// MetricStore queries the metric store of a data source. A call holds no database connection.
type MetricStore interface {
	Query(ctx context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error)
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
	Sources Sources
	Metrics MetricStore
}

// Options are the limits of the queries. Zero means the default of each.
type Options struct {
	// MaxSessions is the most session ids a query of some of the sessions of a scope holds.
	MaxSessions int
	// MaxScannedSessions is the most sessions of a scope decided one by one for a user that
	// reads only some of them.
	MaxScannedSessions int
	// MaxRewrittenBytes is the longest query sent to the metric store, with the conditions of the
	// server. The metric store has to take a query of this length.
	MaxRewrittenBytes int
	// MaxQueryBytes is the longest query of a request.
	MaxQueryBytes int
	// MaxTimeRange is the longest time range of a range query.
	MaxTimeRange time.Duration
	// MaxLookback is the longest range of a range selector or a subquery, nested ones added up.
	MaxLookback time.Duration
	// MaxResponseBytes is the longest answer of the metric store.
	MaxResponseBytes int64
	// MaxConcurrent is the queries of one user that run at once in the process.
	MaxConcurrent int
	// Timeout is the longest a query runs in the metric store.
	Timeout time.Duration
	// Clock tells the time of a query at one time. Nil means the system clock.
	Clock Clock
}

func (o Options) completed() Options {
	if o.MaxSessions <= 0 {
		o.MaxSessions = DefaultMaxSessions
	}
	if o.MaxScannedSessions <= 0 {
		o.MaxScannedSessions = DefaultMaxScannedSessions
	}
	if o.MaxRewrittenBytes <= 0 {
		o.MaxRewrittenBytes = DefaultMaxRewrittenBytes
	}
	if o.MaxQueryBytes <= 0 {
		o.MaxQueryBytes = DefaultMaxQueryBytes
	}
	if o.MaxTimeRange <= 0 {
		o.MaxTimeRange = DefaultMaxTimeRange
	}
	if o.MaxLookback <= 0 {
		o.MaxLookback = DefaultMaxLookback
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = DefaultMaxConcurrent
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Clock == nil {
		o.Clock = systemClock{}
	}
	return o
}

// Service runs the queries of session metrics. Build it with New.
type Service struct {
	store   Store
	sources Sources
	metrics MetricStore
	options Options
	running *running
}

// New returns the Service.
func New(d Deps, o Options) (*Service, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("session metric service: Store is required")
	case d.Sources == nil:
		return nil, errors.New("session metric service: Sources is required")
	case d.Metrics == nil:
		return nil, errors.New("session metric service: Metrics is required")
	}
	o = o.completed()
	return &Service{store: d.Store, sources: d.Sources, metrics: d.Metrics, options: o, running: &running{byUser: map[entity.UserID]int{}, max: o.MaxConcurrent}}, nil
}

// ScopedQuery runs the query over one scope.
func (s *Service) ScopedQuery(ctx context.Context, scope sessionmetric.Scope, in sessionmetric.Input) (metric.Result, error) {
	if scope.Kind == sessionmetric.ScopeGlobal {
		return metric.Result{}, sessionmetric.Invalid("the scope names exactly one entity")
	}
	return s.query(ctx, scope, in)
}

// AdminQuery runs the query over the whole system (a superadmin or a monitor).
func (s *Service) AdminQuery(ctx context.Context, in sessionmetric.Input) (metric.Result, error) {
	return s.query(ctx, sessionmetric.Scope{Kind: sessionmetric.ScopeGlobal}, in)
}

func (s *Service) query(ctx context.Context, scope sessionmetric.Scope, in sessionmetric.Input) (metric.Result, error) {
	var none metric.Result
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(entity.SessionKind{}.Type(), errcode.Read, errcode.Unauthorized)
	}
	if err := s.checkTime(in); err != nil {
		return none, err
	}
	q, err := s.parse(in)
	if err != nil {
		return none, err
	}
	if !s.running.enter(user.ID) {
		return none, sessionmetric.Busy()
	}
	defer s.running.leave(user.ID)
	at := s.options.Clock.Now()
	if in.Time != nil {
		at = *in.Time
	}
	span := period{start: at, end: at}
	if r := in.Range; r != nil {
		span = period{start: r.Start, end: r.End}
	}
	read := q.window(span)
	if !read.storable() {
		return none, sessionmetric.Invalid("the query reads times outside the years 1 to 9999")
	}
	grant, err := s.store.Authorize(ctx, sessionmetric.Request{
		Scope: scope, DataSource: in.DataSource, From: read.start, To: read.end,
		MaxSessions: s.options.MaxSessions, MaxScanned: s.options.MaxScannedSessions,
	})
	if err != nil {
		return none, err
	}
	if len(grant.Sessions) > s.options.MaxSessions {
		return none, sessionmetric.Invalid(fmt.Sprintf(
			"you read only some sessions of the scope and they are over %d: query a smaller scope", s.options.MaxSessions))
	}
	conditions := sessionmetric.Conditions(scope, grant)
	expr, err := q.restrict(conditions, s.options.MaxRewrittenBytes)
	if err != nil {
		return none, err
	}
	if grant.Empty {
		return q.empty(in), nil
	}
	conn, err := s.connection(ctx, grant.DataSource)
	if err != nil {
		return none, err
	}
	return s.send(ctx, conn, metric.Query{
		Expr: expr, Conditions: conditions, At: at, Range: in.Range,
		Timeout: s.options.Timeout, MaxResponseBytes: s.options.MaxResponseBytes,
	})
}

// connection is the data source of id. One removed since Authorize, and one whose secret cannot
// be read, leave no usable store.
func (s *Service) connection(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, error) {
	conn, found, err := s.sources.Connection(ctx, id)
	switch {
	case err != nil && !found:
		return datasource.Connection{}, err
	case err != nil || !found:
		return datasource.Connection{}, metric.NoStore(err)
	}
	return conn, nil
}

// send calls the metric store within the time limit of a query.
func (s *Service) send(ctx context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error) {
	limited, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	res, err := s.metrics.Query(limited, conn, q)
	if err != nil && limited.Err() != nil && ctx.Err() == nil {
		return metric.Result{}, sessionmetric.Invalid("the query ran over the time limit")
	}
	return res, err
}

// running counts the queries of each user that run.
type running struct {
	mu     sync.Mutex
	byUser map[entity.UserID]int
	max    int
}

func (r *running) enter(id entity.UserID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byUser[id] >= r.max {
		return false
	}
	r.byUser[id]++
	return true
}

func (r *running) leave(id entity.UserID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byUser[id]--; r.byUser[id] <= 0 {
		delete(r.byUser, id)
	}
}
