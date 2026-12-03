package validate

import (
	"context"
	"net/http"
)

// StrictHandler and StrictMiddleware are the types of the strict server of oapi-codegen
// (net/http), which every generated tag declares as the same aliases.
type (
	StrictHandler    = func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error)
	StrictMiddleware = func(f StrictHandler, operationID string) StrictHandler
)

// Middleware returns the strict server middleware of a REST tag: it checks the request
// object, whose `Body` holds the decoded body, before the handler runs. Pass it in the
// middlewares of NewStrictHandlerWithOptions.
func (v *Validator) Middleware() StrictMiddleware {
	return func(next StrictHandler, _ string) StrictHandler {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if err := v.Struct(request); err != nil {
				return nil, err
			}
			return next(ctx, w, r, request)
		}
	}
}
