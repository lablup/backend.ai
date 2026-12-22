package auditlogstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// GlobalExport streams the records of every target the search of in matches to sink, newest first,
// with the gate of GlobalSearch. A successful export records an audit entry.
func (s *Store) GlobalExport(ctx context.Context, in auditlog.ExportInput, sink export.Sink[auditlog.Record]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	return pipeline.ReadStream(ctx, s.env, exportRead{s: s, in: in}, sink)
}

// ScopedExport streams the records of the target the search of in matches to sink, newest first,
// with the gate of ScopedSearch. A successful export records an audit entry.
func (s *Store) ScopedExport(ctx context.Context, scopes []auditlog.Target, in auditlog.ExportInput, sink export.Sink[auditlog.Record]) error {
	if err := in.Validate(); err != nil {
		return err
	}
	target, err := auditlog.ScopedTarget(scopes)
	if err != nil {
		return err
	}
	return pipeline.ReadStream(ctx, s.env, exportRead{s: s, in: in, target: &target}, sink)
}

// exportRead is the export of GlobalExport, and of ScopedExport when the target is set.
type exportRead struct {
	s      *Store
	in     auditlog.ExportInput
	target *auditlog.Target
}

func (r exportRead) Requirement() rbac.Requirement { return requirementOf(r.target) }

func (exportRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (exportRead) ExportOperation() rbac.Operation { return auditlog.ExportOperation() }

func (r exportRead) Request() export.Request { return r.in.Request() }

func (r exportRead) Open(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (export.Stream[auditlog.Record], error) {
	st, err := r.s.searcher.GlobalStream(ctx, tx, search.Query{
		Where: search.And(targetCond(r.target), filterCond(r.in.Filter)), Columns: searchColumns(),
	})
	if err != nil {
		return nil, err
	}
	return st, nil
}
