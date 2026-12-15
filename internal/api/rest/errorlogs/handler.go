package errorlogsrest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/errorlogapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/errorlogs/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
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

// GetErrorLog is not implemented: the permission is the read of the owner of the log, which
// the request does not name.
func (h *Handler) GetErrorLog(context.Context, gen.GetErrorLogRequestObject) (gen.GetErrorLogResponseObject, error) {
	return nil, errorlogapi.NotImplemented(errcode.Read, "the get of an error log is not implemented")
}

// UpdateErrorLog is not implemented: the permission is the update of the owner of the log,
// which the request does not name.
func (h *Handler) UpdateErrorLog(context.Context, gen.UpdateErrorLogRequestObject) (gen.UpdateErrorLogResponseObject, error) {
	return nil, errorlogapi.NotImplemented(errcode.Update, "the update of an error log is not implemented")
}

// PartialBulkUpdateErrorLog is not implemented, as UpdateErrorLog.
func (h *Handler) PartialBulkUpdateErrorLog(context.Context, gen.PartialBulkUpdateErrorLogRequestObject) (gen.PartialBulkUpdateErrorLogResponseObject, error) {
	return nil, errorlogapi.NotImplemented(errcode.Update, "the partial bulk update of error logs is not implemented")
}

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
		var d query.Direction
		switch *k.CreatedAt {
		case gen.Asc:
			d = query.Asc
		case gen.Desc:
			d = query.Desc
		default:
			return nil, errorlogapi.InvalidFilter(fmt.Sprintf("%q is not an order direction", string(*k.CreatedAt)))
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
	out := errorlog.Filter{FieldID: uuidFilter(p.id), UserID: uuidFilter(p.userID), IsCleared: p.isCleared, CreatedAt: timeFilter(p.createdAt)}
	if s := p.severity; s != nil {
		out.Severity = severityFilter(*s)
	}
	if f := p.source; f != nil {
		if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
			return out, errorlogapi.InvalidFilter(errorlogapi.UnsupportedStringOperators)
		}
		out.Source = &query.StringFilter{
			Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
			NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
			IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
			INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
		}
	}
	if r := p.requestStatus; r != nil {
		if r.GreaterThan != nil || r.GreaterThanOrEqual != nil || r.LessThan != nil || r.LessThanOrEqual != nil {
			return out, errorlogapi.InvalidFilter(errorlogapi.UnsupportedStatusOperators)
		}
		out.RequestStatus = &errorlog.StatusFilter{}
		if r.Equals != nil {
			v, err := errorlogapi.RequestStatus(errcode.Search, *r.Equals)
			if err != nil {
				return out, err
			}
			out.RequestStatus.Equals = &v
		}
		if r.NotEquals != nil {
			v, err := errorlogapi.RequestStatus(errcode.Search, *r.NotEquals)
			if err != nil {
				return out, err
			}
			out.RequestStatus.NotEquals = &v
		}
	}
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

func severityFilter(f gen.ErrorLogSeverityEnumFilter) *query.EnumFilter[errorlog.Severity] {
	one := func(v *gen.ErrorLogSeverity) *errorlog.Severity {
		if v == nil {
			return nil
		}
		s := errorlog.Severity(*v)
		return &s
	}
	many := func(vs *[]gen.ErrorLogSeverity) []errorlog.Severity {
		if vs == nil {
			return nil
		}
		out := make([]errorlog.Severity, len(*vs))
		for i, v := range *vs {
			out[i] = errorlog.Severity(v)
		}
		return out
	}
	return &query.EnumFilter[errorlog.Severity]{Equals: one(f.Equals), NotEquals: one(f.NotEquals), In: many(f.In), NotIn: many(f.NotIn)}
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}
