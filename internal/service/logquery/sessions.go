package logqueryservice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

const (
	// DefaultMaxSessions is the most session ids a query of some of the sessions of a scope holds.
	DefaultMaxSessions = 200
	// DefaultMaxScannedSessions bounds the decisions of one query.
	DefaultMaxScannedSessions = 10000
	// DefaultLines is the number of lines of a page with no limit.
	DefaultLines            = 100
	DefaultMaxLines         = 1000
	DefaultTimeout          = 30 * time.Second
	DefaultMaxResponseBytes = 8 << 20
	DefaultMaxStoredBytes   = 32 << 20
	DefaultMaxConcurrent    = 5
	// DefaultIngestDelay is how long a line takes to reach a log store.
	DefaultIngestDelay = 10 * time.Second
	// DefaultEndGrace is how long after the end of a session its lines are still read.
	DefaultEndGrace = 5 * time.Minute
)

// Authorizer decides a query of session logs. The store of the log queries implements it.
type Authorizer interface {
	// AuthorizeSessionLogs decides the query for the acting user and returns, read in the
	// transaction of the decision, every registered log data source.
	AuthorizeSessionLogs(ctx context.Context, req sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error)
}

// ReplicaReader reads the replicas of the lines of a page. The store of the log queries
// implements it.
type ReplicaReader interface {
	// ReplicasOfLines decides req for the acting user as AuthorizeSessionLogs does and returns,
	// read by one statement in the transaction of the decision, the replicas of keys.
	ReplicasOfLines(ctx context.Context, req sessionlog.Request, keys sessionlog.LineKeys) (sessionlog.LineReplicas, error)
}

// LogStore queries the log store of a data source. A call holds no database connection.
type LogStore interface {
	Query(ctx context.Context, conn datasource.Connection, q logquery.Query) (logquery.Result, error)
}

// Clock tells the time of a query.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// Options limit a query. A field of zero or less takes its default.
type Options struct {
	// MaxSessions is the most session ids a query of some of the sessions of a scope holds.
	MaxSessions int
	// MaxScannedSessions is the most sessions of a scope decided one by one.
	MaxScannedSessions int
	// DefaultLines is the number of lines of a page with no limit, at most MaxLines.
	DefaultLines int
	// MaxLines is the most lines of a page; a limit over it is rejected.
	MaxLines int
	// Timeout is the longest the log stores of one query run, all added up.
	Timeout time.Duration
	// MaxResponseBytes is the longest answer of one log store, and the most bytes of the bodies
	// of a page.
	MaxResponseBytes int64
	// MaxStoredBytes is the most bytes of the stored outputs of two or more kernels one query
	// reads; one kernel is read whatever its size.
	MaxStoredBytes int64
	// MaxConcurrent is the queries of one user that run at once in the process.
	MaxConcurrent int
	// IngestDelay keeps the most recent lines, which can be incomplete, out of an answer.
	IngestDelay time.Duration
	// EndGrace is how long after the end of a session the query of the session with no end time
	// reads, for the lines its kernels write while they stop.
	EndGrace time.Duration
	// Clock tells the time of a query. Nil means the system clock.
	Clock Clock
}

func (o Options) completed() Options {
	if o.MaxSessions <= 0 {
		o.MaxSessions = DefaultMaxSessions
	}
	if o.MaxScannedSessions <= 0 {
		o.MaxScannedSessions = DefaultMaxScannedSessions
	}
	if o.MaxLines <= 0 {
		o.MaxLines = DefaultMaxLines
	}
	if o.DefaultLines <= 0 {
		o.DefaultLines = DefaultLines
	}
	o.DefaultLines = min(o.DefaultLines, o.MaxLines)
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if o.MaxStoredBytes <= 0 {
		o.MaxStoredBytes = DefaultMaxStoredBytes
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = DefaultMaxConcurrent
	}
	if o.IngestDelay <= 0 {
		o.IngestDelay = DefaultIngestDelay
	}
	if o.EndGrace <= 0 {
		o.EndGrace = DefaultEndGrace
	}
	if o.Clock == nil {
		o.Clock = systemClock{}
	}
	return o
}

// Deps are what Sessions calls.
type Deps struct {
	Authorizer Authorizer
	Logs       LogStore
	Replicas   ReplicaReader
}

// Sessions runs the queries of session logs. Build it with NewSessions.
type Sessions struct {
	deps    Deps
	options Options
	running *running
}

// NewSessions returns the Sessions.
func NewSessions(d Deps, o Options) (*Sessions, error) {
	switch {
	case d.Authorizer == nil:
		return nil, errors.New("session log service: Authorizer is required")
	case d.Logs == nil:
		return nil, errors.New("session log service: Logs is required")
	case d.Replicas == nil:
		return nil, errors.New("session log service: Replicas is required")
	}
	o = o.completed()
	return &Sessions{deps: d, options: o, running: &running{byUser: map[entity.UserID]int{}, max: o.MaxConcurrent}}, nil
}

// ScopedQuery reads the logs of one scope.
func (s *Sessions) ScopedQuery(ctx context.Context, scope sessionlog.Scope, in sessionlog.Input) (sessionlog.Result, error) {
	if scope.Kind == sessionlog.ScopeGlobal {
		return sessionlog.Result{}, sessionlog.Invalid("the scope names exactly one entity")
	}
	return s.query(ctx, scope, in)
}

// AdminQuery reads the logs of the whole system (a superadmin or a monitor).
func (s *Sessions) AdminQuery(ctx context.Context, in sessionlog.Input) (sessionlog.Result, error) {
	return s.query(ctx, sessionlog.Scope{Kind: sessionlog.ScopeGlobal}, in)
}

func (s *Sessions) query(ctx context.Context, scope sessionlog.Scope, in sessionlog.Input) (sessionlog.Result, error) {
	var none sessionlog.Result
	kind := entity.SessionKind{}.Type()
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(kind, errcode.Read, errcode.Unauthorized)
	}
	if err := in.Validate(); err != nil {
		return none, err
	}
	limit := s.options.DefaultLines
	if in.Limit != nil {
		limit = *in.Limit
	}
	if limit > s.options.MaxLines {
		return none, sessionlog.Invalid(fmt.Sprintf("the number of lines is at most %d", s.options.MaxLines))
	}
	replicas := distinct(in.Replicas)
	if len(replicas) > s.options.MaxSessions {
		return none, sessionlog.Invalid(fmt.Sprintf("name at most %d replica ids", s.options.MaxSessions))
	}
	state, err := sessionlog.DecodeCursor(scope, in)
	if err != nil {
		return none, err
	}
	if !s.running.enter(user.ID) {
		return none, logquery.Busy(kind)
	}
	defer s.running.leave(user.ID)
	req := sessionlog.Request{
		Scope: scope, Since: in.Filter.Since, Until: in.Filter.Until, Kernels: in.Filter.Kernels,
		MaxSessions: s.options.MaxSessions, MaxScanned: s.options.MaxScannedSessions,
		MaxStoredBytes: s.options.MaxStoredBytes, Replicas: replicas,
	}
	d, err := s.deps.Authorizer.AuthorizeSessionLogs(ctx, req)
	if err != nil {
		return none, err
	}
	if t := d.Grant.Replicas; t != nil && t.None() {
		return none, nil
	}
	if len(d.Grant.Stored) > 0 {
		// Only the query of one session has a stored output.
		if t := d.Grant.Replicas; t != nil && !slices.Contains(t.Sessions, entity.NewID[entity.SessionKind](scope.ID)) {
			return none, nil
		}
		p := &storedPage{scope: scope, in: in, after: state.Stored, logs: d.Grant.Stored, limit: limit, maxBytes: s.options.MaxResponseBytes}
		res, err := p.page()
		if err != nil {
			return none, err
		}
		return s.withReplicas(ctx, req, res)
	}
	if state.Stored != nil {
		return none, invalidCursor()
	}
	if d.Grant.Partial && d.Grant.PartialDeployments && len(d.Grant.Sessions) == 0 && len(d.Grant.Deployments) == 0 {
		return none, nil
	}
	// A session with no main kernel has no default: no kernel condition would read every kernel.
	if defaults := d.Grant.Defaults; defaults != nil && len(in.Filter.Kernels) == 0 && len(defaults.MainKernels) == 0 {
		return none, nil
	}
	if len(d.Grant.Sessions)+len(d.Grant.Deployments) > s.options.MaxSessions {
		return none, sessionlog.Invalid(fmt.Sprintf(
			"you read only some sessions and deployments of the scope and they are over %d: query a smaller scope", s.options.MaxSessions))
	}
	connections, err := usable(d.Sources)
	if err != nil {
		return none, err
	}
	filter := s.filter(in, d.Grant.Defaults, state.UpperBound)
	if in.Order == logquery.NewestFirst && state.UpperBound == nil {
		state.UpperBound = filter.Until
	}
	if filter.Since != nil && filter.Since.After(*filter.Until) {
		return none, nil
	}
	order := in.Order
	if order == "" {
		order = logquery.OldestFirst
	}
	answers, err := s.ask(ctx, asked{
		connections: connections,
		query: logquery.Query{
			Conditions: sessionlog.Conditions(scope, d.Grant), Filter: filter, Order: order,
			Limit: limit, Timeout: s.options.Timeout, MaxResponseBytes: s.options.MaxResponseBytes,
		},
		positions: state.Positions,
	})
	if err != nil {
		return none, err
	}
	m := &merge{scope: scope, in: in, state: state, answers: answers, limit: limit, maxBytes: s.options.MaxResponseBytes}
	res, err := m.page()
	if err != nil {
		return none, err
	}
	return s.withReplicas(ctx, req, res)
}

// withReplicas sets the replica of each line of the page, reading the replicas of the whole page
// at once.
func (s *Sessions) withReplicas(ctx context.Context, req sessionlog.Request, res sessionlog.Result) (sessionlog.Result, error) {
	var keys sessionlog.LineKeys
	for _, l := range res.Lines {
		switch {
		case !l.SessionID.IsZero():
			keys.Sessions = append(keys.Sessions, l.SessionID)
		case l.Pod != (sessionlog.PodKey{}):
			keys.Pods = append(keys.Pods, l.Pod)
		}
	}
	keys.Sessions, keys.Pods = distinct(keys.Sessions), distinct(keys.Pods)
	if len(keys.Sessions) == 0 && len(keys.Pods) == 0 {
		return res, nil
	}
	found, err := s.deps.Replicas.ReplicasOfLines(ctx, req, keys)
	if err != nil {
		return sessionlog.Result{}, err
	}
	for i := range res.Lines {
		l := &res.Lines[i]
		if l.SessionID.IsZero() {
			l.ReplicaID = found.Pods[l.Pod]
		} else {
			l.ReplicaID = found.Sessions[l.SessionID]
		}
	}
	return res, nil
}

// distinct is values without repeats, in the order they first come.
func distinct[T comparable](values []T) []T {
	seen := make(map[T]bool, len(values))
	var out []T
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// usable returns the connection of each data source once. A data source that cannot be used
// fails the query, as the answer would miss its lines.
func usable(sources []datasource.Source) ([]datasource.Connection, error) {
	if len(sources) == 0 {
		return nil, logquery.NoStore(errors.New("the decision gave no log data source"))
	}
	seen := map[datasourceentity.DataSourceID]bool{}
	var out []datasource.Connection
	for _, source := range sources {
		if source.Err != nil {
			return nil, source.Err
		}
		if !seen[source.Connection.ID] {
			seen[source.Connection.ID] = true
			out = append(out, source.Connection)
		}
	}
	return out, nil
}

// filter is the filter the log stores get. Its Until is the earliest of the end of the input, the
// limit of the ingest delay and upperBound, that of the cursor. The query of one session takes
// its main kernels, its creation and its end for what the input leaves out.
func (s *Sessions) filter(in sessionlog.Input, defaults *sessionlog.SessionDefaults, upperBound *time.Time) logquery.Filter {
	f := in.Filter
	until := s.options.Clock.Now().Add(-s.options.IngestDelay)
	earlier := func(t *time.Time) {
		if t != nil && t.Before(until) {
			until = *t
		}
	}
	earlier(f.Until)
	earlier(upperBound)
	if defaults != nil {
		if len(f.Kernels) == 0 {
			f.Kernels = defaults.MainKernels
		}
		if f.Since == nil {
			f.Since = &defaults.CreatedAt
		}
		if f.Until == nil && defaults.EndedAt != nil {
			end := defaults.EndedAt.Add(s.options.EndGrace)
			earlier(&end)
		}
	}
	f.Until = &until
	return f
}

// asked is the query of the log stores of one request. The After of query is set for each store.
type asked struct {
	connections []datasource.Connection
	query       logquery.Query
	positions   sessionlog.Positions
}

// ask queries the log stores one after another under one time limit. One that fails fails the
// query.
func (s *Sessions) ask(ctx context.Context, a asked) ([]*answered, error) {
	limited, cancel := context.WithTimeout(ctx, s.options.Timeout)
	defer cancel()
	out := make([]*answered, 0, len(a.connections))
	for _, conn := range a.connections {
		q := a.query
		q.After = a.positions[conn.ID]
		res, err := s.deps.Logs.Query(limited, conn, q)
		if err != nil && limited.Err() != nil && ctx.Err() == nil {
			return nil, sessionlog.Invalid("the query ran over the time limit")
		}
		if err != nil {
			return nil, err
		}
		if err := checkAnswer(res); err != nil {
			return nil, err
		}
		out = append(out, &answered{source: conn.ID, result: res})
	}
	return out, nil
}
