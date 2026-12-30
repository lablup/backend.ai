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
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// createInputFake keeps the input the API passed, before the defaults of the store.
type createInputFake struct {
	userapi.Ops
	received *user.CreateInput
}

func (f createInputFake) Create(_ context.Context, in user.CreateInput) (user.User, error) {
	*f.received = in
	return user.User{}, nil
}

func createUserWithDefaults(t *testing.T, input string, received *user.CreateInput) {
	t.Helper()
	root := &resolver.Resolver{}
	root.UseUsers(createInputFake{received: received})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	body, err := json.Marshal(map[string]any{"query": `mutation { createUser(input: ` + input + `) { __typename } }`})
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
}

// gqlgen fills the defaults of the SDL before the resolver runs, so the domain defaults never
// reach a GraphQL create. The two have to be the same values.
func TestGraphQLSDLDefaultsOfUserCreateAreTheDomainDefaults(t *testing.T) {
	var in user.CreateInput
	domain := uuid.Must(uuid.NewV7()).String()
	createUserWithDefaults(t, `{domainId: "`+domain+`", email: "a@example.com", username: "a"}`, &in)
	if in.Role == nil || in.IsActive == nil || in.EmailVerified == nil || in.NeedPasswordChg == nil {
		t.Fatalf("input = %+v, want every default filled by the SDL", in)
	}
	if *in.Role != user.DefaultRole || *in.IsActive != user.DefaultIsActive ||
		*in.EmailVerified != user.DefaultEmailVerified || *in.NeedPasswordChg != user.DefaultNeedPasswordChange {
		t.Errorf("SDL defaults = %v %v %v %v, domain defaults = %v %v %v %v", *in.Role, *in.IsActive, *in.EmailVerified, *in.NeedPasswordChg,
			user.DefaultRole, user.DefaultIsActive, user.DefaultEmailVerified, user.DefaultNeedPasswordChange)
	}
}
