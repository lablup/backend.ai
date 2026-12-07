package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/api/validate"
	domainstore "github.com/lablup/backend.ai/internal/store/postgres/service/domain"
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
	return apiHandler(apiParts{mounts: mounts, schema: es, auth: auth, validator: v})
}

// APIParts is what APIHandlerFrom builds the handler of /api from.
type APIParts struct {
	Mounts    []func(mux *http.ServeMux, baseURL string, v *validate.Validator)
	Schema    graphql.ExecutableSchema
	Auth      middleware.Authenticator
	Validator *validate.Validator
	Positions middleware.PositionReader
}

// APIHandlerFrom is apiHandler for the tests, with the write positions middleware when
// Positions is set.
func APIHandlerFrom(p APIParts) http.Handler {
	return apiHandler(apiParts{mounts: p.Mounts, schema: p.Schema, auth: p.Auth, validator: p.Validator, positions: p.Positions})
}

// DomainStore returns the domain store the server assembled at Start; it is nil before.
func DomainStore(s *Server) *domainstore.Store { return s.stores.domain }

// PositionReader returns the reader of the write positions the server gave the API, nil
// when there is no standby.
func PositionReader(s *Server) middleware.PositionReader { return s.reader }

// APIPrefix is the path the API lives under.
const APIPrefix = apiPrefix
