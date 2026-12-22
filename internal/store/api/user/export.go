package userstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// GlobalExport streams the users the global search of in matches to sink, with the gate of
// GlobalSearch. A filter with no state condition exports the ready users only. A successful
// export records an audit entry.
func (s *Store) GlobalExport(ctx context.Context, in user.ExportInput, sink export.Sink[user.User]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return standard.GlobalExport(ctx, s.std, standard.Export[user.SearchInput, user.User]{Rows: s.rows, In: in.Search(), Op: user.ExportOperation(), Request: in.Request()}, sink)
}

// ScopedExport streams the users the scoped search of in matches in the scopes to sink, with the
// gate of ScopedSearch. A successful export records an audit entry.
func (s *Store) ScopedExport(ctx context.Context, scopes []user.Scope, in user.ExportInput, sink export.Sink[user.User]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return pipeline.ReadStream(ctx, s.std.Pipeline, scopedExport{scopedRead: scopedRead{s: s, scopes: scopes, in: in.Search()}, export: in}, sink)
}

// scopedExport is the export of ScopedExport: the requirement and the read target of the scoped
// search.
type scopedExport struct {
	scopedRead
	export user.ExportInput
}

func (scopedExport) ExportOperation() rbac.Operation { return user.ExportOperation() }

func (r scopedExport) Request() export.Request { return r.export.Request() }

func (r scopedExport) Open(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (export.Stream[user.User], error) {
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
