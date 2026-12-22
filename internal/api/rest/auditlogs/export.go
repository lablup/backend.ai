package auditlogsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/auditlogapi"
	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/rest/auditlogs/gen"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
)

// exportFile is the name of the downloaded file, with no extension.
const exportFile = "audit-logs"

// AdminExportAuditLogs streams the records of the admin search as CSV.
func (h *Handler) AdminExportAuditLogs(ctx context.Context, req gen.AdminExportAuditLogsRequestObject) (gen.AdminExportAuditLogsResponseObject, error) {
	b := req.Body
	in, err := exportInput(b.Fields, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = globalFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[auditlog.Record](func(ctx context.Context, sink export.Sink[auditlog.Record]) error {
		return h.ops.GlobalExport(ctx, in, sink)
	}))
	return adminExport{r}, err
}

// ScopedExportAuditLogs streams the records of the scoped search as CSV.
func (h *Handler) ScopedExportAuditLogs(ctx context.Context, req gen.ScopedExportAuditLogsRequestObject) (gen.ScopedExportAuditLogsResponseObject, error) {
	b := req.Body
	in, err := exportInput(b.Fields, b.Limit)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[auditlog.Record](func(ctx context.Context, sink export.Sink[auditlog.Record]) error {
		return h.ops.ScopedExport(ctx, []auditlog.Target{target(b.Target)}, in, sink)
	}))
	return scopedExport{r}, err
}

// adminExport, scopedExport are the strict responses of the exports.
type (
	adminExport struct {
		exportapi.Response[auditlog.Record]
	}
	scopedExport struct {
		exportapi.Response[auditlog.Record]
	}
)

func (r adminExport) VisitAdminExportAuditLogsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r scopedExport) VisitScopedExportAuditLogsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

// exportResponse builds the response of an export of in: the columns, the encoding and the source.
func (h *Handler) exportResponse(ctx context.Context, encoding *gen.ExportEncoding, in auditlog.ExportInput, src exportapi.Source[auditlog.Record]) (exportapi.Response[auditlog.Record], error) {
	var zero exportapi.Response[auditlog.Record]
	if h.export == nil {
		return zero, errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.Unavailable).WithMsg("the export is not set up")
	}
	enc := ""
	if encoding != nil {
		enc = string(*encoding)
	}
	e, err := export.ParseEncoding(enc)
	if err != nil {
		return zero, auditlogapi.InvalidInput(errcode.Search, err.Error())
	}
	return exportapi.Response[auditlog.Record]{
		Context: ctx, Exporter: h.export, Entity: auditlog.Type(), File: exportFile,
		Table: in.Fields, Encoding: e, Limit: in.Limit, Source: src,
	}, nil
}

// exportInput converts the columns and the limit of an export request.
func exportInput(fields []gen.AuditLogExportField, limit *int) (auditlog.ExportInput, error) {
	var in auditlog.ExportInput
	in.Fields = make(auditlog.ExportFields, len(fields))
	for i, f := range fields {
		var err error
		if in.Fields[i], err = auditlog.ParseExportField(string(f)); err != nil {
			return in, auditlogapi.InvalidInput(errcode.Search, err.Error())
		}
	}
	if limit != nil {
		in.Limit = *limit
	}
	return in, in.Validate()
}
