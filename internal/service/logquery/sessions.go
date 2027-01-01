package logqueryservice

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

const (
	// DefaultMaxSessions is the most session ids a query of some of the sessions of a scope holds.
	DefaultMaxSessions = 200
	// DefaultMaxScannedSessions bounds the decisions of one query.
	DefaultMaxScannedSessions = 10000
)

// Authorizer decides a query of session logs. The store of the log queries implements it.
type Authorizer interface {
	// AuthorizeSessionLogs decides the query for the acting user and reads in the transaction of
	// the decision every log data source the query reads, those of the links of the agents
	// included.
	AuthorizeSessionLogs(ctx context.Context, req sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error)
}

// Deny is the Authorizer that refuses every query.
type Deny struct{}

// AuthorizeSessionLogs returns sessionlog.Forbidden.
func (Deny) AuthorizeSessionLogs(context.Context, sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error) {
	return datasource.DecidedSources[sessionlog.Grant]{}, sessionlog.Forbidden()
}

// Options limit a query. A field of zero or less takes its default.
type Options struct {
	// MaxSessions is the most session ids a query of some of the sessions of a scope holds.
	MaxSessions int
	// MaxScannedSessions is the most sessions of a scope decided one by one.
	MaxScannedSessions int
}

// Deps are what Sessions calls.
type Deps struct {
	Authorizer Authorizer
}

// Sessions runs the queries of session logs. Build it with NewSessions.
type Sessions struct {
	deps    Deps
	options Options
}

// NewSessions returns the Sessions.
func NewSessions(d Deps, o Options) (*Sessions, error) {
	if d.Authorizer == nil {
		return nil, errors.New("session log service: Authorizer is required")
	}
	if o.MaxSessions <= 0 {
		o.MaxSessions = DefaultMaxSessions
	}
	if o.MaxScannedSessions <= 0 {
		o.MaxScannedSessions = DefaultMaxScannedSessions
	}
	return &Sessions{deps: d, options: o}, nil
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
	if err := in.Validate(); err != nil {
		return none, err
	}
	if _, err := sessionlog.DecodeCursor(scope, in); err != nil {
		return none, err
	}
	if _, err := s.deps.Authorizer.AuthorizeSessionLogs(ctx, sessionlog.Request{
		Scope: scope, Since: in.Filter.Since, Until: in.Filter.Until,
		MaxSessions: s.options.MaxSessions, MaxScanned: s.options.MaxScannedSessions,
	}); err != nil {
		return none, err
	}
	return none, logquery.NoStore(errors.New("session logs are not queried from a log store yet"))
}
