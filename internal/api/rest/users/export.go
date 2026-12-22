package usersrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/rest/users/gen"
	"github.com/lablup/backend.ai/internal/api/userapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// exportFile is the name of the downloaded file, with no extension.
const exportFile = "users"

// AdminExportUsers streams the users of the admin search as CSV.
func (h *Handler) AdminExportUsers(ctx context.Context, req gen.AdminExportUsersRequestObject) (gen.AdminExportUsersResponseObject, error) {
	b := req.Body
	in, err := exportInput(b.Fields, b.OrderBy, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = globalFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[user.User](func(ctx context.Context, sink export.Sink[user.User]) error {
		return h.ops.GlobalExport(ctx, in, sink)
	}))
	return adminExport{r}, err
}

// ScopedExportUsers streams the users of the scoped search as CSV.
func (h *Handler) ScopedExportUsers(ctx context.Context, req gen.ScopedExportUsersRequestObject) (gen.ScopedExportUsersResponseObject, error) {
	b := req.Body
	in, err := exportInput(b.Fields, b.OrderBy, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[user.User](func(ctx context.Context, sink export.Sink[user.User]) error {
		return h.ops.ScopedExport(ctx, scopes(b.Scope), in, sink)
	}))
	return scopedExport{r}, err
}

// adminExport, scopedExport are the strict responses of the exports.
type (
	adminExport  struct{ exportapi.Response[user.User] }
	scopedExport struct{ exportapi.Response[user.User] }
)

func (r adminExport) VisitAdminExportUsersResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r scopedExport) VisitScopedExportUsersResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

// exportResponse builds the response of an export of in: the columns, the encoding and the source.
func (h *Handler) exportResponse(ctx context.Context, encoding *gen.ExportEncoding, in user.ExportInput, src exportapi.Source[user.User]) (exportapi.Response[user.User], error) {
	var zero exportapi.Response[user.User]
	if h.export == nil {
		return zero, errcode.NewEntity(user.Type(), errcode.Search, errcode.Unavailable).WithMsg("the export is not set up")
	}
	enc := ""
	if encoding != nil {
		enc = string(*encoding)
	}
	e, err := export.ParseEncoding(enc)
	if err != nil {
		return zero, userapi.InvalidInput(errcode.Search, err.Error())
	}
	return exportapi.Response[user.User]{
		Context: ctx, Exporter: h.export, Entity: user.Type(), File: exportFile,
		Table: in.Fields, Encoding: e, Limit: in.Limit, Source: src,
	}, nil
}

// exportInput converts the columns, the order and the limit of an export request.
func exportInput(fields []gen.UserExportField, orderBy *[]gen.UserOrderBy, limit *int) (user.ExportInput, error) {
	var in user.ExportInput
	in.Fields = make(user.ExportFields, len(fields))
	for i, f := range fields {
		var err error
		if in.Fields[i], err = user.ParseExportField(string(f)); err != nil {
			return in, userapi.InvalidInput(errcode.Search, err.Error())
		}
	}
	if orderBy != nil {
		var err error
		if in.Order, err = orders(*orderBy); err != nil {
			return in, err
		}
	}
	if limit != nil {
		in.Limit = *limit
	}
	return in, in.Validate()
}
