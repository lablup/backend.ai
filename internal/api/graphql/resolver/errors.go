package resolver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// relayDomain is the errcode domain of a Relay id error.
const relayDomain errcode.ErrorDomain = "relay"

// DecodeNodeID returns the GraphQL type name and the uuids in a Relay id, of the form of a
// row or of a relation. An id that does not decode is an errcode.InvalidInput.
func DecodeNodeID(id string) (compat.NodeID, error) {
	v, err := compat.DecodeNode(id)
	if err != nil {
		return compat.NodeID{}, errcode.NewSystem(relayDomain, errcode.Read, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
	}
	return v, nil
}

// DecodeID returns the typed entity id in a Relay id of the GraphQL type typeName. An
// id that does not decode or names another type is an errcode.InvalidInput.
func DecodeID[K entity.Kind](typeName, id string) (entity.ID[K], error) {
	v, err := compat.DecodeID[K](typeName, id)
	if err != nil {
		return entity.ID[K]{}, errcode.NewSystem(relayDomain, errcode.Read, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err)
	}
	return v, nil
}

// ErrorPresenter is the gqlgen error presenter: `extensions.code` is the error_code
// of the errcode.Error in the error; an error of a resolver without one is an internal
// error; a variable that does not coerce (a required input field that is missing or null)
// is `request_parse_bad-request`. The message shows the msg of a 4xx error and the title of a 5xx error, as the
// problem response does. An input validation failure adds `extensions.errors`, the field
// list of the problem `data`. The error is logged once, as Log of problem does.
func ErrorPresenter(ctx context.Context, err error) *gqlerror.Error {
	out := graphql.DefaultErrorPresenter(ctx, err)
	var e *errcode.Error
	if !errors.As(err, &e) && len(out.Path) == 0 {
		// A parse or validation error of the request, not an error of a resolver.
		return out
	}
	if e == nil && graphql.GetFieldContext(ctx) == nil {
		// No field is executing: a variable that does not coerce to its type (a missing or
		// null required input field). The path is not a signal, a client names it with an alias.
		err = errcode.NewSystem(validate.Domain, "parse", errcode.InvalidInput).WithMsg(out.Message).Wrap(err)
	}
	status, body := problem.Of(err)
	problem.Log(ctx, problem.Failure{Status: status, Code: body.ErrorCode, Err: err, Attrs: []slog.Attr{slog.String("path", out.Path.String())}})
	out.Message = body.Msg
	if status >= http.StatusInternalServerError || body.Msg == "" {
		out.Message = body.Title
	}
	out.Extensions = map[string]any{"code": body.ErrorCode}
	if body.Data != nil {
		out.Extensions["errors"] = body.Data.Errors
	}
	return out
}
