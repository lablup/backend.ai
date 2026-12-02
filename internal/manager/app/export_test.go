package app

import (
	"context"
	"io"
	"net/http"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/middleware"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, getenv, stderr)
}

// APIHandler is apiHandler for the tests: the routes of the given tags and schema.
func APIHandler(mounts []func(mux *http.ServeMux, baseURL string), es graphql.ExecutableSchema, auth middleware.Authenticator) http.Handler {
	return apiHandler(mounts, es, auth)
}

// APIPrefix is the path the API lives under.
const APIPrefix = apiPrefix
