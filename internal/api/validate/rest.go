package validate

import (
	"context"
	"io"
	"net/http"
	"reflect"
)

// StrictHandler and StrictMiddleware are the types of the strict server of oapi-codegen
// (net/http), which every generated tag declares as the same aliases.
type (
	StrictHandler    = func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error)
	StrictMiddleware = func(f StrictHandler, operationID string) StrictHandler
)

// Middleware returns the strict server middleware of a REST tag: it checks the request
// body before the handler runs and returns the failure as the handler error, which the
// tag's ResponseErrorHandlerFunc answers as a problem. Pass it in the middlewares of
// NewStrictHandlerWithOptions.
func (v *Validator) Middleware() StrictMiddleware {
	return func(next StrictHandler, _ string) StrictHandler {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if body, ok := requestBody(request); ok {
				if err := v.Check("", body); err != nil {
					return nil, err
				}
			}
			return next(ctx, w, r, request)
		}
	}
}

// requestBody returns the Body field of a generated request object when it holds a
// decoded value (a struct, a list or a map), not a stream.
func requestBody(request any) (any, bool) {
	rv := indirect(reflect.ValueOf(request))
	if rv.Kind() != reflect.Struct {
		return nil, false
	}
	f := indirect(rv.FieldByName("Body"))
	if !f.IsValid() {
		return nil, false
	}
	switch f.Kind() {
	case reflect.Struct, reflect.Slice, reflect.Map:
	default:
		return nil, false
	}
	if f.Type().Implements(reflect.TypeFor[io.Reader]()) {
		return nil, false
	}
	return f.Interface(), true
}
