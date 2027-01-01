// Package sessionlogapi is what the GraphQL resolver and the REST handler of the session log
// queries share. It imports internal/domain only.
package sessionlogapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

// Runner runs the queries of session logs. The service of the session logs implements it; each
// method documents its permission there.
type Runner interface {
	// ScopedQuery reads the logs of one scope.
	ScopedQuery(ctx context.Context, scope sessionlog.Scope, in sessionlog.Input) (sessionlog.Result, error)
	// AdminQuery reads the logs of the whole system.
	AdminQuery(ctx context.Context, in sessionlog.Input) (sessionlog.Result, error)
}

// ScopeIDs are the ids of a scope input, nil for the fields not sent.
type ScopeIDs struct {
	Session, Deployment, User, Project, Domain *uuid.UUID
}

// Scope reads the one id the input holds. An input with none or several is InvalidInput.
func (s ScopeIDs) Scope() (sessionlog.Scope, error) {
	candidates := []struct {
		kind sessionlog.ScopeKind
		id   *uuid.UUID
	}{
		{sessionlog.ScopeSession, s.Session}, {sessionlog.ScopeDeployment, s.Deployment},
		{sessionlog.ScopeUser, s.User}, {sessionlog.ScopeProject, s.Project},
		{sessionlog.ScopeDomain, s.Domain},
	}
	var out sessionlog.Scope
	set := 0
	for _, c := range candidates {
		if c.id != nil {
			out = sessionlog.Scope{Kind: c.kind, ID: *c.id}
			set++
		}
	}
	if set != 1 {
		return sessionlog.Scope{}, sessionlog.Invalid("the scope names exactly one entity")
	}
	return out, nil
}
