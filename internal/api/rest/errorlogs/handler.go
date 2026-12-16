package errorlogsrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/errorlogs/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops errorlogapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops errorlogapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateErrorLog reports an error of the caller.
func (h *Handler) CreateErrorLog(ctx context.Context, req gen.CreateErrorLogRequestObject) (gen.CreateErrorLogResponseObject, error) {
	b := req.Body
	env, err := errorlogapi.Raw(b.ContextEnv)
	if err != nil {
		return nil, err
	}
	in := errorlog.CreateInput{
		Severity: errorlog.Severity(b.Severity), Source: b.Source, Message: b.Message, ContextLang: b.ContextLang,
		ContextEnv: env, RequestURL: b.RequestUrl, Traceback: b.Traceback,
	}
	if b.RequestStatus != nil {
		v, err := errorlogapi.RequestStatus(errcode.Create, *b.RequestStatus)
		if err != nil {
			return nil, err
		}
		in.RequestStatus = &v
	}
	l, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateErrorLog201JSONResponse(response(l)), nil
}

// GetErrorLog reads an error log.
func (h *Handler) GetErrorLog(ctx context.Context, req gen.GetErrorLogRequestObject) (gen.GetErrorLogResponseObject, error) {
	l, err := h.ops.Get(ctx, logID(req.ErrorLogId))
	if err != nil {
		return nil, err
	}
	return gen.GetErrorLog200JSONResponse(response(l)), nil
}

// UpdateErrorLog clears an error log from the list or puts it back.
func (h *Handler) UpdateErrorLog(ctx context.Context, req gen.UpdateErrorLogRequestObject) (gen.UpdateErrorLogResponseObject, error) {
	l, err := h.ops.Update(ctx, logID(req.ErrorLogId), errorlog.UpdateInput{IsCleared: req.Body.IsCleared})
	if err != nil {
		return nil, err
	}
	return gen.UpdateErrorLog200JSONResponse(response(l)), nil
}

// PartialBulkUpdateErrorLog clears or restores each error log of the items.
func (h *Handler) PartialBulkUpdateErrorLog(ctx context.Context, req gen.PartialBulkUpdateErrorLogRequestObject) (gen.PartialBulkUpdateErrorLogResponseObject, error) {
	items := make([]errorlog.BulkUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = errorlog.BulkUpdateItem{ID: logID(it.Id), Input: errorlog.UpdateInput{IsCleared: it.Input.IsCleared}}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkErrorLogPayload{
		Successes: make([]gen.ErrorLog, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, l := range res.Successes {
		out.Successes = append(out.Successes, response(l))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: errorlogapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkUpdateErrorLog200JSONResponse(out), nil
}

func logID(id uuid.UUID) entity.ErrorLogID { return entity.NewFieldID[entity.ErrorLogKind](id) }

// AdminSearchErrorLogs reads one page of the error logs of every user.
func (h *Handler) AdminSearchErrorLogs(ctx context.Context, req gen.AdminSearchErrorLogsRequestObject) (gen.AdminSearchErrorLogsResponseObject, error) {
	var in errorlog.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (errorlog.Filter, error) {
			if b.Filter == nil {
				return errorlog.Filter{}, nil
			}
			return adminFilter(*b.Filter)
		}); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchErrorLogs200JSONResponse(page(res)), nil
}

// ScopedSearchErrorLogs reads one page of the error logs of one user.
func (h *Handler) ScopedSearchErrorLogs(ctx context.Context, req gen.ScopedSearchErrorLogsRequestObject) (gen.ScopedSearchErrorLogsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, func() (errorlog.Filter, error) {
		if b.Filter == nil {
			return errorlog.Filter{}, nil
		}
		return scopedFilter(*b.Filter)
	})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, errorlog.ScopedSearchInput{
		UserID: entity.NewID[entity.UserKind](b.Scope.UserId), SearchInput: in,
	})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchErrorLogs200JSONResponse(page(res)), nil
}

func searchInput(limit, offset *int, order *[]gen.ErrorLogOrderBy, filter func() (errorlog.Filter, error)) (errorlog.SearchInput, error) {
	var in errorlog.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if in.Filter, err = filter(); err != nil {
		return in, err
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(l errorlog.ErrorLog) gen.ErrorLog {
	out := gen.ErrorLog{
		Id: l.ID.UUID(), Severity: gen.ErrorLogSeverity(l.Severity), Source: l.Source, Message: l.Message,
		ContextLang: l.ContextLang, ContextEnv: json.RawMessage(l.ContextEnv), RequestUrl: l.RequestURL,
		Traceback: l.Traceback, IsCleared: l.IsCleared, CreatedAt: l.CreatedAt,
	}
	if l.UserID != nil {
		id := l.UserID.UUID()
		out.UserId = &id
	}
	if l.RequestStatus != nil {
		v := int(*l.RequestStatus)
		out.RequestStatus = &v
	}
	return out
}

func page(res query.Result[errorlog.ErrorLog]) gen.ErrorLogPage {
	out := gen.ErrorLogPage{Items: make([]gen.ErrorLog, 0, len(res.Items)), TotalCount: res.Total}
	for _, l := range res.Items {
		out.Items = append(out.Items, response(l))
	}
	return out
}

func orders(keys []gen.ErrorLogOrderBy) ([]query.Order[errorlog.OrderField], error) {
	out := make([]query.Order[errorlog.OrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(invalid, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[errorlog.OrderField]{Field: errorlog.OrderCreatedAt, Direction: d})
	}
	return out, nil
}

// filterParts are the conditions the admin and the scoped filter share.
type filterParts struct {
	id, userID    *gen.UUIDFilter
	severity      *gen.ErrorLogSeverityEnumFilter
	source        *gen.StringFilter
	isCleared     *bool
	requestStatus *gen.IntFilter
	createdAt     *gen.DateTimeFilter
}

func filterOf(p filterParts) (errorlog.Filter, error) {
	out := errorlog.Filter{FieldID: restfilter.UUID((*restfilter.UUIDInput)(p.id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(p.userID)), IsCleared: p.isCleared, CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(p.createdAt))}
	var err error
	if out.Severity, err = restfilter.EnumFilter[gen.ErrorLogSeverity, errorlog.Severity](invalid, (*restfilter.EnumInput[gen.ErrorLogSeverity])(p.severity)); err != nil {
		return out, err
	}
	out.Source = restfilter.String((*restfilter.StringInput)(p.source))
	out.RequestStatus = restfilter.Int((*restfilter.IntInput)(p.requestStatus))
	return out, nil
}

func adminFilter(f gen.AdminErrorLogFilter) (errorlog.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.UserId, f.Severity, f.Source, f.IsCleared, f.RequestStatus, f.CreatedAt})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedAdmin(f.NOT)
	return out, err
}

func scopedFilter(f gen.ScopedErrorLogFilter) (errorlog.Filter, error) {
	out, err := filterOf(filterParts{f.Id, f.UserId, f.Severity, f.Source, f.IsCleared, f.RequestStatus, f.CreatedAt})
	if err != nil {
		return out, err
	}
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedScoped(f.NOT)
	return out, err
}

func nestedAdmin(list *[]gen.AdminErrorLogFilter) ([]errorlog.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]errorlog.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func nestedScoped(list *[]gen.ScopedErrorLogFilter) ([]errorlog.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]errorlog.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func invalid(msg string) error { return errorlogapi.InvalidFilter(msg) }
