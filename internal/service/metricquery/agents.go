package metricqueryservice

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

// AgentStore is what Agents asks the database. The store of the metric queries implements it.
type AgentStore interface {
	// AuthorizeAgents decides the query for the acting user and reads its data source in the
	// transaction of the decision.
	AuthorizeAgents(ctx context.Context, req agentmetric.Request) (datasource.Decided[agentmetric.Grant], error)
}

// Agents runs the queries of node metrics. Build it with NewAgents.
type Agents struct {
	engine *Engine
	store  AgentStore
}

// NewAgents returns the Agents.
func NewAgents(e *Engine, s AgentStore) (*Agents, error) {
	switch {
	case e == nil:
		return nil, errors.New("agent metric service: Engine is required")
	case s == nil:
		return nil, errors.New("agent metric service: Store is required")
	}
	return &Agents{engine: e, store: s}, nil
}

// ScopedQuery runs the query over one scope.
func (a *Agents) ScopedQuery(ctx context.Context, scope agentmetric.Scope, in metric.Input) (metric.Result, error) {
	if err := scopedAgent(scope); err != nil {
		return metric.Result{}, err
	}
	return a.query(ctx, scope, in)
}

// AdminQuery runs the query over the whole system (a superadmin or a monitor).
func (a *Agents) AdminQuery(ctx context.Context, in metric.Input) (metric.Result, error) {
	return a.query(ctx, agentmetric.Scope{Kind: agentmetric.ScopeGlobal}, in)
}

// ScopedNames lists the metric names of the series of one scope.
func (a *Agents) ScopedNames(ctx context.Context, scope agentmetric.Scope, in metric.ValuesInput) ([]string, error) {
	if err := scopedAgent(scope); err != nil {
		return nil, err
	}
	return a.values(ctx, scope, metric.NameLabel, in)
}

// AdminNames lists the metric names of the whole system (a superadmin or a monitor).
func (a *Agents) AdminNames(ctx context.Context, in metric.ValuesInput) ([]string, error) {
	return a.values(ctx, agentmetric.Scope{Kind: agentmetric.ScopeGlobal}, metric.NameLabel, in)
}

// ScopedLabelValues lists the values of a label of agentmetric.Labels in one scope.
func (a *Agents) ScopedLabelValues(ctx context.Context, scope agentmetric.Scope, label string, in metric.ValuesInput) ([]string, error) {
	if err := scopedAgent(scope); err != nil {
		return nil, err
	}
	if err := checkAgentLabel(label); err != nil {
		return nil, err
	}
	return a.values(ctx, scope, label, in)
}

// AdminLabelValues is ScopedLabelValues of the whole system (a superadmin or a monitor).
func (a *Agents) AdminLabelValues(ctx context.Context, label string, in metric.ValuesInput) ([]string, error) {
	if err := checkAgentLabel(label); err != nil {
		return nil, err
	}
	return a.values(ctx, agentmetric.Scope{Kind: agentmetric.ScopeGlobal}, label, in)
}

func scopedAgent(scope agentmetric.Scope) error {
	if scope.Kind == agentmetric.ScopeGlobal {
		return agentmetric.Invalid("the scope names exactly one entity")
	}
	return nil
}

func checkAgentLabel(label string) error {
	if !slices.Contains(agentmetric.Labels(), label) {
		return agentmetric.Invalid(fmt.Sprintf("the values of the label are not listed: give one of %v", agentmetric.Labels()))
	}
	return nil
}

func (a *Agents) query(ctx context.Context, scope agentmetric.Scope, in metric.Input) (metric.Result, error) {
	return a.engine.query(ctx, queryRequest{kind: entity.AgentKind{}.Type(), in: in}, a.authorizer(scope, in.DataSource))
}

func (a *Agents) values(ctx context.Context, scope agentmetric.Scope, label string, in metric.ValuesInput) ([]string, error) {
	return a.engine.values(ctx, valuesRequest{kind: entity.AgentKind{}.Type(), label: label, in: in}, a.authorizer(scope, in.DataSource))
}

// authorizer asks the store for the decision of scope.
func (a *Agents) authorizer(scope agentmetric.Scope, asked *datasourceentity.DataSourceID) authorizer {
	return func(ctx context.Context, _ period) (grant, error) {
		d, err := a.store.AuthorizeAgents(ctx, agentmetric.Request{Scope: scope, DataSource: asked})
		if err != nil {
			return grant{}, err
		}
		return grant{Conditions: agentmetric.Conditions(scope), Source: d.Source}, nil
	}
}
