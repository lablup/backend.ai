package sessionlogsrest

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessionlogs/gen"
	"github.com/lablup/backend.ai/internal/api/sessionlogapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	runner sessionlogapi.Runner
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, runner sessionlogapi.Runner, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{runner: runner},
		[]gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  problem.RequestError,
			ResponseErrorHandlerFunc: problem.ResponseError,
		})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// ScopedSearchSessionLogsCursor reads one page of the logs of one scope after a cursor.
func (h *Handler) ScopedSearchSessionLogsCursor(ctx context.Context, req gen.ScopedSearchSessionLogsCursorRequestObject) (gen.ScopedSearchSessionLogsCursorResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	res, err := h.runner.ScopedQuery(ctx, scope, input(queryBody{
		since: b.Since, until: b.Until, kernels: b.KernelIds, replicas: b.ReplicaIds, stream: b.Stream,
		contains: b.Contains, order: b.Order, limit: b.Limit, after: b.After,
	}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchSessionLogsCursor200JSONResponse(connection(res)), nil
}

// AdminSearchSessionLogsCursor reads one page of the logs of the whole system after a cursor.
func (h *Handler) AdminSearchSessionLogsCursor(ctx context.Context, req gen.AdminSearchSessionLogsCursorRequestObject) (gen.AdminSearchSessionLogsCursorResponseObject, error) {
	b := req.Body
	res, err := h.runner.AdminQuery(ctx, input(queryBody{
		since: b.Since, until: b.Until, kernels: b.KernelIds, replicas: b.ReplicaIds, stream: b.Stream,
		contains: b.Contains, order: b.Order, limit: b.Limit, after: b.After,
	}))
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchSessionLogsCursor200JSONResponse(connection(res)), nil
}

// scopeOf reads the scope of a body, which the validator requires.
func scopeOf(s *gen.SessionLogScope) (sessionlog.Scope, error) {
	var ids sessionlogapi.ScopeIDs
	if s != nil {
		ids = sessionlogapi.ScopeIDs{
			Session: s.SessionId, Deployment: s.DeploymentId, User: s.UserId, Project: s.ProjectId,
			Domain: s.DomainId,
		}
	}
	return ids.Scope()
}

// queryBody are the fields both bodies share.
type queryBody struct {
	since, until *time.Time
	kernels      *[]openapi_types.UUID
	replicas     *[]openapi_types.UUID
	stream       *gen.SessionLogStream
	contains     *string
	order        *gen.SessionLogOrder
	limit        *int
	after        *string
}

func input(b queryBody) sessionlog.Input {
	out := sessionlog.Input{Filter: logquery.Filter{Since: b.since, Until: b.until}, Limit: b.limit}
	if b.kernels != nil {
		out.Filter.Kernels = make([]entity.KernelID, len(*b.kernels))
		for i, id := range *b.kernels {
			out.Filter.Kernels[i] = entity.NewFieldID[entity.KernelKind](id)
		}
	}
	if b.replicas != nil {
		for _, id := range *b.replicas {
			out.Replicas = append(out.Replicas, entity.NewID[deploymententity.ReplicaKind](id))
		}
	}
	if b.stream != nil {
		out.Filter.Stream = logquery.Stream(*b.stream)
	}
	if b.contains != nil {
		out.Filter.Contains = *b.contains
	}
	if b.order != nil {
		out.Order = logquery.Order(*b.order)
	}
	if b.after != nil {
		out.Cursor = *b.after
	}
	return out
}

func connection(r sessionlog.Result) gen.SessionLogConnection {
	out := gen.SessionLogConnection{
		Edges:    make([]gen.SessionLogEdge, len(r.Lines)),
		PageInfo: gen.PageInfo{HasNextPage: r.HasNextPage},
	}
	for i, l := range r.Lines {
		out.Edges[i] = gen.SessionLogEdge{Node: line(l), Cursor: cursor(l)}
	}
	if n := len(r.Lines); n > 0 {
		out.PageInfo.StartCursor = cursor(r.Lines[0])
		out.PageInfo.EndCursor = cursor(r.Lines[n-1])
	}
	return out
}

// cursor is the cursor of a line, nil when the query cannot be read on from it.
func cursor(l sessionlog.Line) *string {
	if l.Cursor == "" {
		return nil
	}
	return &l.Cursor
}

func line(l sessionlog.Line) gen.SessionLog {
	out := gen.SessionLog{Time: l.Time, Body: l.Body}
	// A line of a replica without a session has neither id.
	if !l.SessionID.IsZero() {
		out.SessionId = new(l.SessionID.UUID())
	}
	if l.KernelID.UUID() != uuid.Nil {
		out.KernelId = new(l.KernelID.UUID())
	}
	if !l.ReplicaID.IsZero() {
		out.ReplicaId = new(l.ReplicaID.UUID())
	}
	if l.Stream != "" {
		s := gen.SessionLogStream(l.Stream)
		out.Stream = &s
	}
	return out
}
