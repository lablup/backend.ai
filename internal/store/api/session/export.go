package sessionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// GlobalExport streams the sessions the global search of in matches to sink, with the gate of
// GlobalSearch. A successful export records an audit entry.
func (s *Store) GlobalExport(ctx context.Context, in session.ExportInput, sink export.Sink[session.Session]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return standard.GlobalExport(ctx, s.std, standard.Export[session.SearchInput, session.Session]{Rows: s.rows, In: in.Search(), Op: session.ExportOperation(), Request: in.Request()}, sink)
}

// ScopedExport streams the sessions the scoped search of in matches in the scopes to sink, with the
// gate of ScopedSearch. A successful export records an audit entry.
func (s *Store) ScopedExport(ctx context.Context, scopes []session.Scope, in session.ExportInput, sink export.Sink[session.Session]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return pipeline.ReadStream(ctx, s.std.Pipeline, scopedExport{scopedRead: scopedRead{s: s, scopes: scopes, in: in.Search()}, export: in}, sink)
}

// MyExport streams the sessions of the acting user the search of in matches to sink.
func (s *Store) MyExport(ctx context.Context, in session.ExportInput, sink export.Sink[session.Session]) error {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return errcode.NewEntity(session.Type(), errcode.Search, errcode.Unauthorized)
	}
	return s.ScopedExport(ctx, []session.Scope{session.UserScope(user.ID)}, in, sink)
}

// scopedExport is the export of ScopedExport: the requirement and the read target of the scoped
// search.
type scopedExport struct {
	scopedRead
	export session.ExportInput
}

func (scopedExport) ExportOperation() rbac.Operation { return session.ExportOperation() }

func (r scopedExport) Request() export.Request { return r.export.Request() }

func (r scopedExport) Open(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (export.Stream[session.Session], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return nil, err
	}
	scopes, err := r.s.rowScopes(ctx, tx, g.Scopes)
	if err != nil {
		return nil, err
	}
	if len(scopes) == 0 {
		return export.Empty[session.Session](), nil
	}
	st, err := r.s.searcher.ScopedStream(ctx, tx, scopes, q)
	if err != nil {
		return nil, err
	}
	return st, nil
}
