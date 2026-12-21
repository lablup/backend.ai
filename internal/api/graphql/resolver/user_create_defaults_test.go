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
	usersrest "github.com/lablup/backend.ai/internal/api/rest/users"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// createdUser is what the API shows of a user the two create paths made.
type createdUser struct {
	Role           string
	IsActive       bool
	EmailVerified  bool
	ChangeRequired bool
}

// userOpsFake makes the user the way the store does: the values left nil take the defaults of
// user.CreateInput.WithDefaults.
type userOpsFake struct {
	userapi.Ops
	// received is the input the API passed, before the defaults.
	received *user.CreateInput
}

func (f userOpsFake) Create(_ context.Context, in user.CreateInput) (user.User, error) {
	if f.received != nil {
		*f.received = in
	}
	in = in.WithDefaults()
	return user.User{
		ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Username: in.Username, Email: in.Email,
		Role: *in.Role, IsActive: *in.IsActive, EmailVerified: *in.EmailVerified,
		Password: &user.Password{ChangeRequired: *in.NeedPasswordChg},
	}, nil
}

func (userOpsFake) ResourceGroupAssignmentLists(context.Context, []entity.UserID) (query.Partial[entity.UserID, resourcegroup.UserAssignmentList], error) {
	return query.Partial[entity.UserID, resourcegroup.UserAssignmentList]{}, nil
}

type userStorageFake struct{}

func (userStorageFake) UserAssignmentLists(context.Context, []entity.UserID) (query.Partial[entity.UserID, storagegroup.UserAssignmentList], error) {
	return query.Partial[entity.UserID, storagegroup.UserAssignmentList]{}, nil
}

func createUserByREST(t *testing.T, body string) createdUser {
	t.Helper()
	mux := http.NewServeMux()
	usersrest.Mount(mux, "/api", usersrest.Stores{Ops: userOpsFake{}, Storage: userStorageFake{}}, validate.New())
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v2/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("REST status = %d, body = %s", rec.Code, rec.Body)
	}
	var out struct {
		Role          string `json:"role"`
		IsActive      bool   `json:"is_active"`
		EmailVerified bool   `json:"email_verified"`
		Password      struct {
			ChangeRequired bool `json:"change_required"`
		} `json:"password"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return createdUser{strings.ToLower(out.Role), out.IsActive, out.EmailVerified, out.Password.ChangeRequired}
}

func createUserByGraphQL(t *testing.T, input string, received *user.CreateInput) createdUser {
	t.Helper()
	root := &resolver.Resolver{}
	root.UseUsers(userOpsFake{received: received})
	h := resolver.NewHandler(gen.NewExecutableSchema(gen.Config{Resolvers: root}), validate.New(), root)
	body, err := json.Marshal(map[string]any{
		"query": `mutation { createUser(input: ` + input + `) { role isActive emailVerified password { changeRequired } } }`,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/admin/gql", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out struct {
		Data struct {
			CreateUser struct {
				Role          string `json:"role"`
				IsActive      bool   `json:"isActive"`
				EmailVerified bool   `json:"emailVerified"`
				Password      struct {
					ChangeRequired bool `json:"changeRequired"`
				} `json:"password"`
			} `json:"createUser"`
		} `json:"data"`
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
	c := out.Data.CreateUser
	return createdUser{strings.ToLower(c.Role), c.IsActive, c.EmailVerified, c.Password.ChangeRequired}
}

// The same input with the optional fields left out makes the same user through REST and
// GraphQL, and a field that is set is the same too.
func TestCreateUserTakesTheSameValuesThroughRESTAndGraphQL(t *testing.T) {
	domain := uuid.Must(uuid.NewV7()).String()
	for name, c := range map[string]struct {
		rest, gql string
		want      createdUser
	}{
		"optional fields left out": {
			`{"domain_id":"` + domain + `","email":"a@example.com","username":"a","password":"pw"}`,
			`{domainId: "` + domain + `", email: "a@example.com", username: "a", password: "pw"}`,
			createdUser{Role: "user", IsActive: true, EmailVerified: true, ChangeRequired: false},
		},
		"every field set": {
			`{"domain_id":"` + domain + `","email":"a@example.com","username":"a","password":"pw","role":"monitor","is_active":false,"email_verified":false,"need_password_change":true}`,
			`{domainId: "` + domain + `", email: "a@example.com", username: "a", password: "pw", role: MONITOR, isActive: false, emailVerified: false, needPasswordChange: true}`,
			createdUser{Role: "monitor", IsActive: false, EmailVerified: false, ChangeRequired: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			rest, gql := createUserByREST(t, c.rest), createUserByGraphQL(t, c.gql, nil)
			if rest != gql {
				t.Errorf("REST made %+v, GraphQL made %+v", rest, gql)
			}
			if rest != c.want {
				t.Errorf("made %+v, want %+v", rest, c.want)
			}
		})
	}
}

// gqlgen fills the defaults of the SDL before the resolver runs, so the domain defaults never
// reach a GraphQL create. The two have to be the same values.
func TestGraphQLSDLDefaultsOfUserCreateAreTheDomainDefaults(t *testing.T) {
	var in user.CreateInput
	domain := uuid.Must(uuid.NewV7()).String()
	createUserByGraphQL(t, `{domainId: "`+domain+`", email: "a@example.com", username: "a"}`, &in)
	if in.Role == nil || in.IsActive == nil || in.EmailVerified == nil || in.NeedPasswordChg == nil {
		t.Fatalf("input = %+v, want every default filled by the SDL", in)
	}
	if *in.Role != user.DefaultRole || *in.IsActive != user.DefaultIsActive ||
		*in.EmailVerified != user.DefaultEmailVerified || *in.NeedPasswordChg != user.DefaultNeedPasswordChange {
		t.Errorf("SDL defaults = %v %v %v %v, domain defaults = %v %v %v %v", *in.Role, *in.IsActive, *in.EmailVerified, *in.NeedPasswordChg,
			user.DefaultRole, user.DefaultIsActive, user.DefaultEmailVerified, user.DefaultNeedPasswordChange)
	}
}
