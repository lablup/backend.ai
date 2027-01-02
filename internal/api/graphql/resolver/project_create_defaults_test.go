package resolver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/project"
)

// projectInputFake keeps the input the API passed, before the defaults of the store.
type projectInputFake struct {
	projectapi.Ops
	received *project.CreateInput
}

func (f projectInputFake) Create(_ context.Context, in project.CreateInput) (project.Project, error) {
	*f.received = in
	return project.Project{}, nil
}

// gqlgen fills the default of the SDL before the resolver runs, so the domain default never
// reaches a GraphQL create that leaves the type out. The two have to be the same value.
func TestGraphQLSDLDefaultOfProjectCreateIsTheDomainDefault(t *testing.T) {
	var in project.CreateInput
	root := &resolver.Resolver{}
	root.UseProjects(projectInputFake{received: &in})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	input := `{domainId: "` + uuid.Must(uuid.NewV7()).String() + `", name: "p"}`
	body, err := json.Marshal(map[string]any{"query": `mutation { createProject(input: ` + input + `) { __typename } }`})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	if len(out.Errors) > 0 {
		t.Fatalf("GraphQL errors = %+v", out.Errors)
	}
	if in.Type == nil || *in.Type != project.DefaultKind {
		t.Errorf("SDL default = %v, domain default = %q", in.Type, project.DefaultKind)
	}
}
