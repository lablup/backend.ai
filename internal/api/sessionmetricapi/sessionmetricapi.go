// Package sessionmetricapi is what the GraphQL resolver and the REST handler of the session
// metric queries share. It imports internal/domain only.
package sessionmetricapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

// Runner runs the PromQL queries of session metrics and lists their names and label values. The service of the session metrics
// implements it; each method documents its permission there.
type Runner interface {
	// ScopedQuery runs the query over one scope.
	ScopedQuery(ctx context.Context, scope sessionmetric.Scope, in sessionmetric.Input) (metric.Result, error)
	// AdminQuery runs the query over the whole system.
	AdminQuery(ctx context.Context, in sessionmetric.Input) (metric.Result, error)
	// ScopedNames lists the metric names of one scope.
	ScopedNames(ctx context.Context, scope sessionmetric.Scope, in metric.ValuesInput) ([]string, error)
	// AdminNames lists the metric names of the whole system.
	AdminNames(ctx context.Context, in metric.ValuesInput) ([]string, error)
	// ScopedLabelValues lists the values of a label in one scope.
	ScopedLabelValues(ctx context.Context, scope sessionmetric.Scope, label string, in metric.ValuesInput) ([]string, error)
	// AdminLabelValues lists the values of a label over the whole system.
	AdminLabelValues(ctx context.Context, label string, in metric.ValuesInput) ([]string, error)
}

// ScopeIDs are the ids of a scope input, nil for the fields not sent.
type ScopeIDs struct {
	Session, Deployment, User, Project, Domain, Agent, ResourceGroup *uuid.UUID
}

// Scope reads the one id the input holds. An input with none or several is InvalidInput.
func (s ScopeIDs) Scope() (sessionmetric.Scope, error) {
	candidates := []struct {
		kind sessionmetric.ScopeKind
		id   *uuid.UUID
	}{
		{sessionmetric.ScopeSession, s.Session}, {sessionmetric.ScopeDeployment, s.Deployment},
		{sessionmetric.ScopeUser, s.User}, {sessionmetric.ScopeProject, s.Project},
		{sessionmetric.ScopeDomain, s.Domain}, {sessionmetric.ScopeAgent, s.Agent},
		{sessionmetric.ScopeResourceGroup, s.ResourceGroup},
	}
	var out sessionmetric.Scope
	set := 0
	for _, c := range candidates {
		if c.id != nil {
			out = sessionmetric.Scope{Kind: c.kind, ID: *c.id}
			set++
		}
	}
	if set != 1 {
		return sessionmetric.Scope{}, sessionmetric.Invalid("the scope names exactly one entity")
	}
	return out, nil
}
