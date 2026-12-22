package projectstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// GlobalExport streams the projects the global search of in matches to sink, with the gate of
// GlobalSearch. A filter with no state condition exports the ready projects only. A successful
// export records an audit entry.
func (s *Store) GlobalExport(ctx context.Context, in project.ExportInput, sink export.Sink[project.Project]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return standard.GlobalExport(ctx, s.std, standard.Export[project.SearchInput, project.Project]{Rows: s.rows, In: in.Search(), Op: project.ExportOperation(), Request: in.Request()}, sink)
}

// ScopedExport streams the projects the scoped search of in matches in the scopes to sink, with the
// gate of ScopedSearch. A successful export records an audit entry.
func (s *Store) ScopedExport(ctx context.Context, scopes []project.Scope, in project.ExportInput, sink export.Sink[project.Project]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return pipeline.ReadStream(ctx, s.std.Pipeline, scopedExport{scopedRead: scopedRead{s: s, scopes: scopes, in: in.Search()}, export: in}, sink)
}

// MyExport streams the projects the acting user is in that the search of in matches to sink.
func (s *Store) MyExport(ctx context.Context, in project.ExportInput, sink export.Sink[project.Project]) error {
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return errcode.NewEntity(project.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedExport(ctx, []project.Scope{project.UserScope(acting.ID)}, in, sink)
}

// scopedExport is the export of ScopedExport: the requirement and the read target of the scoped
// search.
type scopedExport struct {
	scopedRead
	export project.ExportInput
}

func (scopedExport) ExportOperation() rbac.Operation { return project.ExportOperation() }

func (r scopedExport) Request() export.Request { return r.export.Request() }

func (r scopedExport) Open(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (export.Stream[project.Project], error) {
	in, err := r.s.rows.SearchQuery(r.in)
	if err != nil {
		return nil, err
	}
	scope, err := r.s.scopeCond(ctx, tx, r.scopes)
	if err != nil {
		return nil, err
	}
	lim, err := r.s.limitsOf(ctx, tx, r.in.Filter, scope)
	if err != nil {
		return nil, err
	}
	in.Where = search.And(scope, r.s.withDefaultStateLimited(r.in.Filter, lim))
	st, err := r.s.searcher.GlobalStream(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	return st, nil
}
