package metricqueryservice

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

// SessionStore is what Sessions asks the database. The store of the metric queries implements it.
type SessionStore interface {
	// AuthorizeSessions decides the query for the acting user and reads its data source in the
	// transaction of the decision.
	AuthorizeSessions(ctx context.Context, req sessionmetric.Request) (datasource.Decided[sessionmetric.Grant], error)
}

// Sessions runs the queries of session metrics. Build it with NewSessions.
type Sessions struct {
	engine *Engine
	store  SessionStore
}

// NewSessions returns the Sessions.
func NewSessions(e *Engine, s SessionStore) (*Sessions, error) {
	switch {
	case e == nil:
		return nil, errors.New("session metric service: Engine is required")
	case s == nil:
		return nil, errors.New("session metric service: Store is required")
	}
	return &Sessions{engine: e, store: s}, nil
}

// ScopedQuery runs the query over one scope.
func (s *Sessions) ScopedQuery(ctx context.Context, scope sessionmetric.Scope, in sessionmetric.Input) (metric.Result, error) {
	if err := scoped(scope); err != nil {
		return metric.Result{}, err
	}
	return s.query(ctx, scope, in)
}

// AdminQuery runs the query over the whole system (a superadmin or a monitor).
func (s *Sessions) AdminQuery(ctx context.Context, in sessionmetric.Input) (metric.Result, error) {
	return s.query(ctx, sessionmetric.Scope{Kind: sessionmetric.ScopeGlobal}, in)
}

// ScopedNames lists the metric names of the series of one scope.
func (s *Sessions) ScopedNames(ctx context.Context, scope sessionmetric.Scope, in metric.ValuesInput) ([]string, error) {
	if err := scoped(scope); err != nil {
		return nil, err
	}
	return s.values(ctx, scope, metric.NameLabel, in)
}

// AdminNames lists the metric names of the whole system (a superadmin or a monitor).
func (s *Sessions) AdminNames(ctx context.Context, in metric.ValuesInput) ([]string, error) {
	return s.values(ctx, sessionmetric.Scope{Kind: sessionmetric.ScopeGlobal}, metric.NameLabel, in)
}

// ScopedLabelValues lists the values of a label of sessionmetric.Labels in one scope.
func (s *Sessions) ScopedLabelValues(ctx context.Context, scope sessionmetric.Scope, label string, in metric.ValuesInput) ([]string, error) {
	if err := scoped(scope); err != nil {
		return nil, err
	}
	if err := checkLabel(label); err != nil {
		return nil, err
	}
	return s.values(ctx, scope, label, in)
}

// AdminLabelValues is ScopedLabelValues of the whole system (a superadmin or a monitor).
func (s *Sessions) AdminLabelValues(ctx context.Context, label string, in metric.ValuesInput) ([]string, error) {
	if err := checkLabel(label); err != nil {
		return nil, err
	}
	return s.values(ctx, sessionmetric.Scope{Kind: sessionmetric.ScopeGlobal}, label, in)
}

func scoped(scope sessionmetric.Scope) error {
	if scope.Kind == sessionmetric.ScopeGlobal {
		return sessionmetric.Invalid("the scope names exactly one entity")
	}
	return nil
}

func checkLabel(label string) error {
	if !slices.Contains(sessionmetric.Labels(), label) {
		return sessionmetric.Invalid(fmt.Sprintf("the values of the label are not listed: give one of %v", sessionmetric.Labels()))
	}
	return nil
}

func (s *Sessions) query(ctx context.Context, scope sessionmetric.Scope, in sessionmetric.Input) (metric.Result, error) {
	return s.engine.query(ctx, queryRequest{kind: entity.SessionKind{}.Type(), in: in}, s.authorizer(scope, in.DataSource))
}

func (s *Sessions) values(ctx context.Context, scope sessionmetric.Scope, label string, in metric.ValuesInput) ([]string, error) {
	return s.engine.values(ctx, valuesRequest{kind: entity.SessionKind{}.Type(), label: label, in: in}, s.authorizer(scope, in.DataSource))
}

// authorizer asks the store for the decision of scope.
func (s *Sessions) authorizer(scope sessionmetric.Scope, asked *datasourceentity.DataSourceID) authorizer {
	return func(ctx context.Context, read period) (grant, error) {
		o := s.engine.options
		d, err := s.store.AuthorizeSessions(ctx, sessionmetric.Request{
			Scope: scope, DataSource: asked, From: read.start, To: read.end,
			MaxSessions: o.MaxSessions, MaxScanned: o.MaxScannedSessions,
		})
		if err != nil {
			return grant{}, err
		}
		if max(len(d.Grant.Sessions)+len(d.Grant.Deployments), len(d.Grant.Hidden)) > o.MaxSessions {
			return grant{}, sessionmetric.Invalid(fmt.Sprintf(
				"you read only some sessions and deployments of the scope and they are over %d: query a smaller scope", o.MaxSessions))
		}
		return grant{Conditions: sessionmetric.Conditions(scope, d.Grant), Source: d.Source}, nil
	}
}
