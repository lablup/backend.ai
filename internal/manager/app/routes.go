package app

import (
	"net/http"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/resolver"
	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// apiPrefix is the path every REST tag and the GraphQL endpoint live under.
	apiPrefix = "/api"
	// graphQLPath is the path of the GraphQL endpoint.
	graphQLPath = apiPrefix + "/graphql"
)

// restMount registers the routes of one REST tag on mux below baseURL.
type restMount = func(mux *http.ServeMux, baseURL string)

// restMounts lists the REST tags that moved. A tag adds one line:
//
//	domainsrest.Mount(mux, baseURL, domainService),
func restMounts() []restMount {
	return []restMount{}
}

// executableSchema returns the GraphQL schema with its root resolver. An entity that
// moved adds its Service to the Resolver here.
func executableSchema() graphql.ExecutableSchema {
	return gen.NewExecutableSchema(gen.Config{Resolvers: &resolver.Resolver{}})
}

// apiHandler returns the handler of every path under apiPrefix: the REST tags in
// mounts and the GraphQL endpoint of es, behind the request id, log and panic
// recovery middleware. A path no tag registered answers 404.
func apiHandler(mounts []restMount, es graphql.ExecutableSchema) http.Handler {
	mux := http.NewServeMux()
	for _, mount := range mounts {
		mount(mux, apiPrefix)
	}
	mux.Handle("POST "+graphQLPath, resolver.NewHandler(es))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		problem.Write(w, r, errcode.NewSystem("route", "dispatch", errcode.NotFound).WithMsg("no such route"))
	})
	return middleware.Chain(middleware.RequestID, middleware.Log, middleware.Recover)(mux)
}
