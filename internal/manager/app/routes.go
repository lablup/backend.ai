package app

import (
	"net/http"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

const (
	// apiPrefix is the path every REST tag and the GraphQL endpoint live under.
	apiPrefix = "/api"
	// graphQLPath is the path of the GraphQL endpoint.
	graphQLPath = apiPrefix + "/admin/gql"
)

// restMount registers the routes of one REST tag on mux below baseURL.
type restMount = func(mux *http.ServeMux, baseURL string, v *validate.Validator)

// restMounts lists the REST tags that moved. A tag adds one line:
//
//	func(mux *http.ServeMux, baseURL string, v *validate.Validator) { domainsrest.Mount(mux, baseURL, domainService, v) },
func restMounts() []restMount {
	return []restMount{}
}

// executableSchema returns the GraphQL schema with its root resolver. An entity that
// moved adds its Ops to the Resolver here.
func executableSchema() graphql.ExecutableSchema {
	return gen.NewExecutableSchema(gen.Config{Resolvers: &resolver.Resolver{}})
}

// noAuthenticator rejects every request: the manager has no Authenticator configured.
type noAuthenticator struct{}

func (noAuthenticator) Authenticate(*http.Request) (rbac.Principal, error) {
	return rbac.Principal{}, errcode.NewSystem("auth", "authenticate", errcode.Unauthorized).WithMsg("no authenticator is configured")
}

// apiHandler returns the handler of every path under apiPrefix: the REST tags in
// mounts and the GraphQL endpoint of es, behind the request id, client address, log, panic recovery
// and authentication middleware. A nil auth rejects every request with 401. A path no
// tag registered answers 404 to an authenticated caller.
func apiHandler(mounts []restMount, es graphql.ExecutableSchema, auth middleware.Authenticator, v *validate.Validator) http.Handler {
	if auth == nil {
		auth = noAuthenticator{}
	}
	mux := http.NewServeMux()
	for _, mount := range mounts {
		mount(mux, apiPrefix, v)
	}
	mux.Handle("POST "+graphQLPath, resolver.NewHandler(es, v))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, r, errcode.NewSystem("route", "dispatch", errcode.NotFound).WithMsg("no such route"))
	})
	return middleware.Chain(middleware.RequestID, middleware.ClientIP(nil), middleware.Log, middleware.Recover, middleware.Authenticate(auth))(mux)
}
