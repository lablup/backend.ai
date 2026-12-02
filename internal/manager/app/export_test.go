package app

import (
	"context"
	"io"
	"net/http"

	"github.com/99designs/gqlgen/graphql"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, getenv, stderr)
}

// APIHandler is apiHandler for the tests: the routes of the given tags and schema.
func APIHandler(mounts []func(mux *http.ServeMux, baseURL string), es graphql.ExecutableSchema) http.Handler {
	return apiHandler(mounts, es)
}

// APIPrefix is the path the API lives under.
const APIPrefix = apiPrefix
