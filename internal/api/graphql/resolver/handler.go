package resolver

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// NewHandler returns the HTTP handler of an executable schema: POST of a GraphQL
// request, introspection, the check of the input arguments by v before a resolver
// runs, and the error presenter that sets `extensions.code`.
func NewHandler(es graphql.ExecutableSchema, v *validate.Validator) http.Handler {
	srv := handler.New(es)
	srv.AroundFields(v.FieldMiddleware())
	srv.AddTransport(transport.POST{})
	srv.Use(extension.Introspection{})
	srv.SetErrorPresenter(ErrorPresenter)
	srv.SetRecoverFunc(func(ctx context.Context, v any) error {
		slog.ErrorContext(ctx, "graphql resolver panicked", "panic", v, "stack", string(debug.Stack()))
		return errcode.NewSystem("server", "handle", errcode.Internal)
	})
	return srv
}
