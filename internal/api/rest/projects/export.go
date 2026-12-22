package projectsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/exportapi"
	"github.com/lablup/backend.ai/internal/api/projectapi"
	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/project"
)

// exportFile is the name of the downloaded file, with no extension.
const exportFile = "projects"

// AdminExportProjects streams the projects of the admin search as CSV.
func (h *Handler) AdminExportProjects(ctx context.Context, req gen.AdminExportProjectsRequestObject) (gen.AdminExportProjectsResponseObject, error) {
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
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[project.Project](func(ctx context.Context, sink export.Sink[project.Project]) error {
		return h.ops.GlobalExport(ctx, in, sink)
	}))
	return adminExport{r}, err
}

// ScopedExportProjects streams the projects of the scoped search as CSV.
func (h *Handler) ScopedExportProjects(ctx context.Context, req gen.ScopedExportProjectsRequestObject) (gen.ScopedExportProjectsResponseObject, error) {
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
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[project.Project](func(ctx context.Context, sink export.Sink[project.Project]) error {
		return h.ops.ScopedExport(ctx, scopes(b.Scope), in, sink)
	}))
	return scopedExport{r}, err
}

// MyExportProjects streams the projects of the caller as CSV.
func (h *Handler) MyExportProjects(ctx context.Context, req gen.MyExportProjectsRequestObject) (gen.MyExportProjectsResponseObject, error) {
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
	r, err := h.exportResponse(ctx, b.Encoding, in, exportapi.SourceFunc[project.Project](func(ctx context.Context, sink export.Sink[project.Project]) error {
		return h.ops.MyExport(ctx, in, sink)
	}))
	return myExport{r}, err
}

// adminExport, scopedExport and myExport are the strict responses of the exports.
type (
	adminExport struct {
		exportapi.Response[project.Project]
	}
	scopedExport struct {
		exportapi.Response[project.Project]
	}
	myExport struct {
		exportapi.Response[project.Project]
	}
)

func (r adminExport) VisitAdminExportProjectsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r scopedExport) VisitScopedExportProjectsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

func (r myExport) VisitMyExportProjectsResponse(w http.ResponseWriter) error {
	return r.Write(w)
}

// exportResponse builds the response of an export of in: the columns, the encoding and the source.
func (h *Handler) exportResponse(ctx context.Context, encoding *gen.ExportEncoding, in project.ExportInput, src exportapi.Source[project.Project]) (exportapi.Response[project.Project], error) {
	var zero exportapi.Response[project.Project]
	if h.export == nil {
		return zero, errcode.NewEntity(project.Type(), errcode.Search, errcode.Unavailable).WithMsg("the export is not set up")
	}
	enc := ""
	if encoding != nil {
		enc = string(*encoding)
	}
	e, err := export.ParseEncoding(enc)
	if err != nil {
		return zero, projectapi.InvalidInput(errcode.Search, err.Error())
	}
	return exportapi.Response[project.Project]{
		Context: ctx, Exporter: h.export, Entity: project.Type(), File: exportFile,
		Table: in.Fields, Encoding: e, Limit: in.Limit, Source: src,
	}, nil
}

// exportInput converts the columns, the order and the limit of an export request.
func exportInput(fields []gen.ProjectExportField, orderBy *[]gen.ProjectOrderBy, limit *int) (project.ExportInput, error) {
	var in project.ExportInput
	in.Fields = make(project.ExportFields, len(fields))
	for i, f := range fields {
		var err error
		if in.Fields[i], err = project.ParseExportField(string(f)); err != nil {
			return in, projectapi.InvalidInput(errcode.Search, err.Error())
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
