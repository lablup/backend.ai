package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/historyapi/historyapitest"
	"github.com/lablup/backend.ai/internal/api/idlecheckerapi"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/sessionapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

type fakeIdleCheckers struct{ idlecheckerapi.Ops }

func (fakeIdleCheckers) GlobalSearch(context.Context, idlechecker.SearchInput) (query.Result[idlechecker.IdleChecker], error) {
	return query.Result[idlechecker.IdleChecker]{Items: []idlechecker.IdleChecker{}}, nil
}

func (fakeIdleCheckers) ListUnderScopes(_ context.Context, in idlechecker.ScopeListInput) ([]idlechecker.ScopeList, error) {
	return []idlechecker.ScopeList{{ScopeID: in.Scopes[0], Page: query.Result[idlechecker.Binding]{Items: []idlechecker.Binding{}}}}, nil
}

func (fakeIdleCheckers) ListSessionChecks(_ context.Context, in idlechecker.SessionCheckListInput) (idlechecker.SessionCheckLists, error) {
	return idlechecker.SessionCheckLists{Successes: []idlechecker.SessionCheckList{{
		SessionID: in.Sessions[0], Page: query.Result[idlechecker.SessionCheck]{Items: []idlechecker.SessionCheck{}},
	}}}, nil
}

type fakeProjects struct{ projectapi.Ops }

func (fakeProjects) Get(_ context.Context, id entity.ProjectID) (project.Project, error) {
	return project.Project{ID: id}, nil
}

type fakeSessions struct{ sessionapi.Ops }

func (fakeSessions) Get(_ context.Context, id entity.SessionID) (session.Session, error) {
	return session.Session{ID: id}, nil
}

func (fakeSessions) Details(_ context.Context, ids []entity.SessionID) (query.Partial[entity.SessionID, session.Detail], error) {
	var out query.Partial[entity.SessionID, session.Detail]
	for _, id := range ids {
		out.Successes = append(out.Successes, session.Detail{SessionID: id})
	}
	return out, nil
}

// The fields of the idle checker answer data, not `not-implemented`: `Project.idleCheckers`,
// `adminIdleCheckers` and `Session.idleChecks`.
func TestIdleCheckerFieldsAreImplemented(t *testing.T) {
	res := &resolver.Resolver{History: &historyapitest.Fake{}}
	res.UseIdleCheckers(fakeIdleCheckers{})
	res.UseProjects(fakeProjects{})
	res.UseSessions(fakeSessions{})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: res}), validate.New(), res)

	id := newID()
	for name, q := range map[string]string{
		"adminIdleCheckers":    `query { adminIdleCheckers { totalCount } }`,
		"Project.idleCheckers": `query { project(id: "` + id + `") { idleCheckers { totalCount } } }`,
		"Session.idleChecks":   `query { session(id: "` + id + `") { idleChecks { totalCount } } }`,
	} {
		t.Run(name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"query": q})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var out response
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("body %q: %v", rec.Body, err)
			}
			if len(out.Errors) > 0 {
				t.Fatalf("errors = %+v", out.Errors)
			}
		})
	}
}
