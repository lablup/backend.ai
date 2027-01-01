package logqueryservice_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

type deny struct{}

func (deny) AuthorizeSessionLogs(context.Context, sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error) {
	return datasource.DecidedSources[sessionlog.Grant]{}, sessionlog.Forbidden()
}

type allow struct{}

func (allow) AuthorizeSessionLogs(context.Context, sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error) {
	return datasource.DecidedSources[sessionlog.Grant]{}, nil
}

func TestFirstImplementations(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: uuid.Must(uuid.NewV7())}
	for _, c := range []struct {
		name       string
		authorizer logqueryservice.Authorizer
		want       errcode.Kind
	}{
		{"a refused query", deny{}, errcode.Forbidden},
		{"an allowed query has no log store", allow{}, errcode.Unavailable},
	} {
		s, err := logqueryservice.NewSessions(logqueryservice.Deps{Authorizer: c.authorizer}, logqueryservice.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ScopedQuery(t.Context(), scope, sessionlog.Input{}); !errors.Is(err, c.want) {
			t.Errorf("%s, scoped: got %v, want %s", c.name, err, c.want)
		}
		if _, err := s.AdminQuery(t.Context(), sessionlog.Input{}); !errors.Is(err, c.want) {
			t.Errorf("%s, admin: got %v, want %s", c.name, err, c.want)
		}
	}
}
