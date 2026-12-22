package sessionsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/rest/sessions/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// exportFile is the name of the downloaded file, with no extension.
const exportFile = "sessions"

// AdminExportSessions streams the sessions of the admin search as CSV.
func (h *Handler) AdminExportSessions(ctx context.Context, req gen.AdminExportSessionsRequestObject) (gen.AdminExportSessionsResponseObject, error) {
	b := req.Body
	in, err := exportInput(b.Fields, b.OrderBy, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = filter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[session.Session](func(ctx context.Context, sink export.Sink[session.Session]) error {
		return h.ops.GlobalExport(ctx, in, sink)
	}))
	return adminExport{r}, err
}

// ScopedExportSessions streams the sessions of the scoped search as CSV.
func (h *Handler) ScopedExportSessions(ctx context.Context, req gen.ScopedExportSessionsRequestObject) (gen.ScopedExportSessionsResponseObject, error) {
	b := req.Body
	scopes, err := scopes(b.Scope)
	if err != nil {
		return nil, err
	}
	in, err := exportInput(b.Fields, b.OrderBy, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[session.Session](func(ctx context.Context, sink export.Sink[session.Session]) error {
		return h.ops.ScopedExport(ctx, scopes, in, sink)
	}))
	return scopedExport{r}, err
}

// MyExportSessions streams the sessions of the caller as CSV.
func (h *Handler) MyExportSessions(ctx context.Context, req gen.MyExportSessionsRequestObject) (gen.MyExportSessionsResponseObject, error) {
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
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[session.Session](func(ctx context.Context, sink export.Sink[session.Session]) error {
		return h.ops.MyExport(ctx, in, sink)
	}))
	return myExport{r}, err
}

// adminExport, scopedExport and myExport are the strict responses of the three exports.
type (
	adminExport struct {
		exportapi.Response[session.Session]
	}
	scopedExport struct {
		exportapi.Response[session.Session]
	}
	myExport struct {
		exportapi.Response[session.Session]
	}
)

func (r adminExport) VisitAdminExportSessionsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r scopedExport) VisitScopedExportSessionsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r myExport) VisitMyExportSessionsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

// exportResponse builds the response of an export of in: the columns, the encoding and the source.
func (h *Handler) exportResponse(ctx context.Context, encoding *gen.ExportEncoding, in session.ExportInput, src exportapi.Source[session.Session]) (exportapi.Response[session.Session], error) {
	var zero exportapi.Response[session.Session]
	if h.export == nil {
		return zero, errcode.NewEntity(session.Type(), errcode.Search, errcode.Unavailable).WithMsg("the export is not set up")
	}
	enc := ""
	if encoding != nil {
		enc = string(*encoding)
	}
	e, err := export.ParseEncoding(enc)
	if err != nil {
		return zero, invalidSearch(err.Error())
	}
	return exportapi.Response[session.Session]{
		Context: ctx, Exporter: h.export, Entity: session.Type(), File: exportFile,
		Table: in.Fields, Encoding: e, Limit: in.Limit, Source: src,
	}, nil
}

// exportInput converts the columns, the order and the limit of an export request.
func exportInput(fields []gen.SessionExportField, orderBy *[]gen.SessionOrderBy, limit *int) (session.ExportInput, error) {
	var in session.ExportInput
	in.Fields = make(session.ExportFields, len(fields))
	for i, f := range fields {
		var err error
		if in.Fields[i], err = session.ParseExportField(string(f)); err != nil {
			return in, invalidSearch(err.Error())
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
