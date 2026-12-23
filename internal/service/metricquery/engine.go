package metricqueryservice

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/prometheus/common/model"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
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
	DefaultMaxValues         = 10000
	// DefaultValuesRange is the time a list of names or label values reads with no start.
	DefaultValuesRange = time.Hour
)

// Sources reads the data source a store chose. The data source store implements it.
type Sources interface {
	// Connection returns the data source of id with its secret, and false when there is none; an
	// error with true is a secret that cannot be read.
	Connection(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, bool, error)
}

// MetricStore queries the metric store of a data source. A call holds no database connection.
type MetricStore interface {
	Query(ctx context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error)
	LabelValues(ctx context.Context, conn datasource.Connection, q metric.ValuesQuery) ([]string, error)
}

// Clock tells the time of a query at one time.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// EngineDeps are the objects the Engine calls.
type EngineDeps struct {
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
	// MaxTimeRange is the longest time range of a range query and of a list of names or values.
	MaxTimeRange time.Duration
	// MaxLookback is the longest range of a range selector or a subquery, nested ones added up.
	MaxLookback time.Duration
	// MaxResponseBytes is the longest answer of the metric store.
	MaxResponseBytes int64
	// MaxConcurrent is the queries of one user that run at once in the process.
	MaxConcurrent int
	// Timeout is the longest a query runs in the metric store.
	Timeout time.Duration
	// MaxValues is the most metric names or label values a list holds; the rest are left out.
	MaxValues int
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
	if o.MaxValues <= 0 {
		o.MaxValues = DefaultMaxValues
	}
	if o.Clock == nil {
		o.Clock = systemClock{}
	}
	return o
}

// Engine checks and sends the queries of Sessions and Agents, which share it so that the queries
// of a user are counted together. Build it with NewEngine.
type Engine struct {
	sources Sources
	metrics MetricStore
	options Options
	running *running
}

// NewEngine returns the Engine.
func NewEngine(d EngineDeps, o Options) (*Engine, error) {
	switch {
	case d.Sources == nil:
		return nil, errors.New("metric query service: Sources is required")
	case d.Metrics == nil:
		return nil, errors.New("metric query service: Metrics is required")
	}
	o = o.completed()
	return &Engine{sources: d.Sources, metrics: d.Metrics, options: o, running: &running{byUser: map[entity.UserID]int{}, max: o.MaxConcurrent}}, nil
}

// grant is what the decision of a scope allows: the conditions of every series selector and the
// data source.
type grant struct {
	conditions []metric.Condition
	source     datasourceentity.DataSourceID
}

// authorizer decides the scope of a request over the period the request reads.
type authorizer func(ctx context.Context, read period) (grant, error)

// queryRequest is a PromQL query of the metrics of kind.
type queryRequest struct {
	kind entity.Type
	in   metric.Input
}

// query checks the query and its cost, adds the conditions authorize grants and sends it.
func (e *Engine) query(ctx context.Context, r queryRequest, authorize authorizer) (metric.Result, error) {
	var none metric.Result
	user, err := actingUser(ctx, r.kind)
	if err != nil {
		return none, err
	}
	if err := e.checkTime(r.kind, r.in); err != nil {
		return none, err
	}
	q, err := e.parse(r.kind, r.in)
	if err != nil {
		return none, err
	}
	if !e.running.enter(user) {
		return none, metric.Busy(r.kind)
	}
	defer e.running.leave(user)
	at := e.options.Clock.Now()
	if r.in.Time != nil {
		at = *r.in.Time
	}
	span := period{start: at, end: at}
	if tr := r.in.Range; tr != nil {
		span = period{start: tr.Start, end: tr.End}
	}
	read := q.window(span)
	if !read.storable() {
		return none, metric.Invalid(r.kind, "the query reads times outside the years 1 to 9999")
	}
	g, err := authorize(ctx, read)
	if err != nil {
		return none, err
	}
	expr, err := q.restrict(g.conditions, e.options.MaxRewrittenBytes)
	if err != nil {
		return none, err
	}
	conn, err := e.connection(ctx, g.source)
	if err != nil {
		return none, err
	}
	limited, cancel := context.WithTimeout(ctx, e.options.Timeout)
	defer cancel()
	res, err := e.metrics.Query(limited, conn, metric.Query{
		Expr: expr, Conditions: g.conditions, At: at, Range: r.in.Range,
		Timeout: e.options.Timeout, MaxResponseBytes: e.options.MaxResponseBytes,
	})
	if err != nil && overTime(ctx, limited) {
		return none, metric.Invalid(r.kind, timeoutMessage)
	}
	return res, err
}

// valuesRequest is a list of the values of label over the series of kind.
type valuesRequest struct {
	kind  entity.Type
	label string
	in    metric.ValuesInput
}

// values lists the values of a label under the conditions authorize grants.
func (e *Engine) values(ctx context.Context, r valuesRequest, authorize authorizer) ([]string, error) {
	user, err := actingUser(ctx, r.kind)
	if err != nil {
		return nil, err
	}
	end := e.options.Clock.Now()
	if r.in.End != nil {
		end = *r.in.End
	}
	read := period{start: end.Add(-DefaultValuesRange), end: end}
	if r.in.Start != nil {
		read.start = *r.in.Start
	}
	switch {
	case read.end.Before(read.start):
		return nil, metric.Invalid(r.kind, "the end of the time range is before its start")
	case !read.storable():
		return nil, metric.Invalid(r.kind, "the query reads times outside the years 1 to 9999")
	case read.end.Sub(read.start) > e.options.MaxTimeRange:
		return nil, metric.Invalid(r.kind, fmt.Sprintf("the time range is longer than %s", model.Duration(e.options.MaxTimeRange)))
	}
	if !e.running.enter(user) {
		return nil, metric.Busy(r.kind)
	}
	defer e.running.leave(user)
	g, err := authorize(ctx, read)
	if err != nil {
		return nil, err
	}
	conn, err := e.connection(ctx, g.source)
	if err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeout(ctx, e.options.Timeout)
	defer cancel()
	res, err := e.metrics.LabelValues(limited, conn, metric.ValuesQuery{
		Label: r.label, Conditions: g.conditions, Start: read.start, End: read.end, Limit: e.options.MaxValues,
		Timeout: e.options.Timeout, MaxResponseBytes: e.options.MaxResponseBytes,
	})
	if err != nil && overTime(ctx, limited) {
		return nil, metric.Invalid(r.kind, timeoutMessage)
	}
	return res, err
}

const timeoutMessage = "the query ran over the time limit"

// overTime reports that the time limit of the query ended it, not the request.
func overTime(request, limited context.Context) bool {
	return limited.Err() != nil && request.Err() == nil
}

func actingUser(ctx context.Context, kind entity.Type) (entity.UserID, error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return entity.UserID{}, errcode.NewEntity(kind, errcode.Read, errcode.Unauthorized)
	}
	return user.ID, nil
}

// connection is the data source of id. One removed since the decision, and one whose secret
// cannot be read, leave no usable store.
func (e *Engine) connection(ctx context.Context, id datasourceentity.DataSourceID) (datasource.Connection, error) {
	conn, found, err := e.sources.Connection(ctx, id)
	switch {
	case err != nil && !found:
		return datasource.Connection{}, err
	case err != nil || !found:
		return datasource.Connection{}, metric.NoStore(err)
	}
	return conn, nil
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
