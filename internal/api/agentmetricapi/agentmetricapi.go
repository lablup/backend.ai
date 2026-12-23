// Package agentmetricapi is what the GraphQL resolver and the REST handler of the node metric
// queries share. It imports internal/domain only.
package agentmetricapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

// Runner runs the PromQL queries of node metrics and lists their names and label values. The
// service of the node metrics implements it; each method documents its permission there.
type Runner interface {
	// ScopedQuery runs the query over one scope.
	ScopedQuery(ctx context.Context, scope agentmetric.Scope, in metric.Input) (metric.Result, error)
	// AdminQuery runs the query over the whole system.
	AdminQuery(ctx context.Context, in metric.Input) (metric.Result, error)
	// ScopedNames lists the metric names of one scope.
	ScopedNames(ctx context.Context, scope agentmetric.Scope, in metric.ValuesInput) ([]string, error)
	// AdminNames lists the metric names of the whole system.
	AdminNames(ctx context.Context, in metric.ValuesInput) ([]string, error)
	// ScopedLabelValues lists the values of a label in one scope.
	ScopedLabelValues(ctx context.Context, scope agentmetric.Scope, label string, in metric.ValuesInput) ([]string, error)
	// AdminLabelValues lists the values of a label over the whole system.
	AdminLabelValues(ctx context.Context, label string, in metric.ValuesInput) ([]string, error)
}

// ScopeIDs are the ids of a scope input, nil for the fields not sent.
type ScopeIDs struct {
	Agent, ResourceGroup *uuid.UUID
}

// Scope reads the one id the input holds. An input with none or both is InvalidInput.
func (s ScopeIDs) Scope() (agentmetric.Scope, error) {
	switch {
	case s.Agent != nil && s.ResourceGroup == nil:
		return agentmetric.Scope{Kind: agentmetric.ScopeAgent, ID: *s.Agent}, nil
	case s.ResourceGroup != nil && s.Agent == nil:
		return agentmetric.Scope{Kind: agentmetric.ScopeResourceGroup, ID: *s.ResourceGroup}, nil
	}
	return agentmetric.Scope{}, agentmetric.Invalid("the scope names exactly one entity")
}
