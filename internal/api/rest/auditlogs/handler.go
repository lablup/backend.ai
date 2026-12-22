package auditlogsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/auditlogapi"
	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/auditlogs/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    auditlogapi.Ops
	export *exportapi.Exporter
}

// Stores are what the routes of the tag read: the Ops of the entity and the limits of the exports.
type Stores struct {
	Ops auditlogapi.Ops
	// Export holds the limits of the CSV exports.
	Export *exportapi.Exporter
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, stores Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Ops, export: stores.Export}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchAuditLogs reads one page of the records of every target by offset.
func (h *Handler) AdminSearchAuditLogs(ctx context.Context, req gen.AdminSearchAuditLogsRequestObject) (gen.AdminSearchAuditLogsResponseObject, error) {
	var in auditlog.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchAuditLogs200JSONResponse(logPage(res)), nil
}

// ScopedSearchAuditLogs reads one page of the records of one target by offset.
func (h *Handler) ScopedSearchAuditLogs(ctx context.Context, req gen.ScopedSearchAuditLogsRequestObject) (gen.ScopedSearchAuditLogsResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := auditlog.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, []auditlog.Target{target(b.Target)}, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchAuditLogs200JSONResponse(logPage(res)), nil
}

// AdminSearchAuditLogsCursor reads one page of the records of every target after a cursor.
func (h *Handler) AdminSearchAuditLogsCursor(ctx context.Context, req gen.AdminSearchAuditLogsCursorRequestObject) (gen.AdminSearchAuditLogsCursorResponseObject, error) {
	var in auditlog.CursorSearchInput
	if b := req.Body; b != nil {
		in.After, in.Limit = b.After, b.Limit
		if b.Filter != nil {
			f, err := globalFilter(*b.Filter)
			if err != nil {
				return nil, err
			}
			in.Filter = f
		}
	}
	page, err := h.ops.GlobalCursorSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchAuditLogsCursor200JSONResponse(connection(page)), nil
}

// ScopedSearchAuditLogsCursor reads one page of the records of one target after a cursor.
func (h *Handler) ScopedSearchAuditLogsCursor(ctx context.Context, req gen.ScopedSearchAuditLogsCursorRequestObject) (gen.ScopedSearchAuditLogsCursorResponseObject, error) {
	b := req.Body
	in := auditlog.CursorSearchInput{After: b.After, Limit: b.Limit}
	if b.Filter != nil {
		f, err := scopedFilter(*b.Filter)
		if err != nil {
			return nil, err
		}
		in.Filter = f
	}
	page, err := h.ops.ScopedCursorSearch(ctx, []auditlog.Target{target(b.Target)}, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchAuditLogsCursor200JSONResponse(connection(page)), nil
}

// SearchAuditLogScopes reads one page of the scopes of a record by offset.
func (h *Handler) SearchAuditLogScopes(ctx context.Context, req gen.SearchAuditLogScopesRequestObject) (gen.SearchAuditLogScopesResponseObject, error) {
	page, err := pageinput.Args{Limit: req.Body.Limit, Offset: req.Body.Offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := h.ops.SearchScopes(ctx, entity.NewFieldID[entity.AuditLogKind](req.AuditLogId), page)
	if err != nil {
		return nil, err
	}
	out := gen.AuditLogScopePage{Items: make([]gen.AuditLogScope, len(res.Items)), TotalCount: res.Total}
	for i, s := range res.Items {
		out.Items[i] = gen.AuditLogScope{ScopeType: string(s.Type), ScopeId: s.ID}
	}
	return gen.SearchAuditLogScopes200JSONResponse(out), nil
}

func target(t gen.AuditLogTargetInput) auditlog.Target {
	if t.TriggeredByUserId != nil {
		u := entity.NewID[entity.UserKind](*t.TriggeredByUserId)
		return auditlog.Target{User: &u}
	}
	e := entity.RuntimeID{Type: entity.Type(t.Entity.Type), UUID: t.Entity.Id}
	return auditlog.Target{Entity: &e}
}

func logPage(res query.Result[auditlog.Record]) gen.AuditLogPage {
	out := gen.AuditLogPage{Items: make([]gen.AuditLog, len(res.Items)), TotalCount: res.Total}
	for i, r := range res.Items {
		out.Items[i] = record(r)
	}
	return out
}

func connection(p auditlog.CursorPage) gen.AuditLogConnection {
	out := gen.AuditLogConnection{
		Edges:    make([]gen.AuditLogEdge, len(p.Items)),
		PageInfo: gen.PageInfo{HasNextPage: p.HasNext},
	}
	for i, it := range p.Items {
		out.Edges[i] = gen.AuditLogEdge{Node: record(it.Record), Cursor: it.Cursor}
	}
	if n := len(p.Items); n > 0 {
		out.PageInfo.StartCursor = &p.Items[0].Cursor
		out.PageInfo.EndCursor = &p.Items[n-1].Cursor
	}
	return out
}

func record(r auditlog.Record) gen.AuditLog {
	out := gen.AuditLog{
		Id:          r.ID.UUID(),
		ActionId:    r.ActionID,
		ActionName:  r.ActionName,
		Operation:   gen.AuditLogOperation(r.Operation),
		EntityType:  r.EntityType,
		EntityId:    r.EntityID,
		Status:      gen.AuditLogStatus(r.Status),
		Description: r.Description,
		TriggeredBy: r.TriggeredBy,
		ActedAs:     r.ActedAs,
		RequestId:   r.RequestID,
		ClientIp:    r.ClientIP,
		CreatedAt:   r.CreatedAt,
		Scopes:      make([]gen.AuditLogScope, len(r.Scopes)),
	}
	if r.ActionKind != nil {
		k := gen.AuditLogActionKind(*r.ActionKind)
		out.ActionKind = &k
	}
	if r.Duration != nil {
		ms := float32(r.Duration.Seconds() * 1000)
		out.DurationMs = &ms
	}
	for i, s := range r.Scopes {
		out.Scopes[i] = gen.AuditLogScope{ScopeType: string(s.Type), ScopeId: s.ID}
	}
	return out
}
