package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/validate"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, process{getenv: getenv, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))})
}

// SetupLogger is setupLogger for the tests.
func SetupLogger(w io.Writer) *slog.Logger { return setupLogger(w) }

// RunWithLogger is run with the given logger and no environment.
func RunWithLogger(ctx context.Context, args []string, stderr io.Writer, log *slog.Logger) int {
	return run(ctx, args, process{getenv: func(string) string { return "" }, stderr: stderr, log: log})
}

// APIHandler is apiHandler for the tests: the routes of the given tags and schema.
func APIHandler(mounts []func(mux *http.ServeMux, baseURL string, v *validate.Validator), es graphql.ExecutableSchema, auth middleware.Authenticator, v *validate.Validator) http.Handler {
	return apiHandler(mounts, es, auth, v)
}

// APIPrefix is the path the API lives under.
const APIPrefix = apiPrefix
