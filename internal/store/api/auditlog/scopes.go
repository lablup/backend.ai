package auditlogstore

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/auditlog/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// SearchScopes reads one page of the scopes of the record by offset, with the total, in the order
// of scope type, then scope id. The gate is the READ of any one candidate owner of the record
// (the entity it is about, each scope it recorded, the user who triggered it), or the global READ
// of the records (rbac.FieldOwnerCandidatesRequirement). Every scope of a readable record is read.
func (s *Store) SearchScopes(ctx context.Context, id entity.AuditLogID, page query.Page) (query.Result[auditlog.Scope], error) {
	return pipeline.Read(ctx, s.env, scopeRead{s: s, id: id, page: page})
}

// scopeRead is the read of SearchScopes.
type scopeRead struct {
	s    *Store
	id   entity.AuditLogID
	page query.Page
}

func (scopeRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerCandidatesRequirement{Op: auditlog.ScopeSearchOperation(), Global: auditlog.SearchOperation()}
}

func (scopeRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

// FieldOwners returns the candidate owners of the record, or NotFound when it does not exist.
func (r scopeRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	found, err := r.s.q.AuditLogExists(ctx, tx, r.id.UUID())
	if err != nil {
		return nil, db.TranslateSearchError(err, auditlog.Type())
	}
	if !found {
		return nil, errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.NotFound)
	}
	rows, err := r.s.q.ListAuditLogOwnerCandidates(ctx, tx, r.id.UUID())
	if err != nil {
		return nil, db.TranslateSearchError(err, auditlog.Type())
	}
	out := make([]entity.RuntimeID, 0, len(rows))
	for _, row := range rows {
		if row.OwnerType.Valid && row.OwnerID.Valid {
			out = append(out, entity.RuntimeID{Type: entity.Type(row.OwnerType.String), UUID: row.OwnerID.UUID})
		}
	}
	return out, nil
}

func (r scopeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[auditlog.Scope], error) {
	var zero query.Result[auditlog.Scope]
	if err := r.page.Validate(); err != nil {
		return zero, errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(err.Error())
	}
	total, err := r.s.q.CountAuditLogScopes(ctx, tx, r.id.UUID())
	if err != nil {
		return zero, db.TranslateSearchError(err, auditlog.Type())
	}
	limit, offset := r.page.EffectiveLimit(), r.page.EffectiveOffset()
	rows, err := r.s.q.PageAuditLogScopes(ctx, tx, sqlgen.PageAuditLogScopesParams{
		AuditLogID: r.id.UUID(), RowLimit: int32(min(limit, math.MaxInt32)), RowOffset: int32(min(offset, math.MaxInt32)),
	})
	if err != nil {
		return zero, db.TranslateSearchError(err, auditlog.Type())
	}
	items := make([]auditlog.Scope, len(rows))
	for i, row := range rows {
		items[i] = auditlog.Scope{Type: entity.Type(row.ScopeType), ID: row.ScopeID}
	}
	return query.Result[auditlog.Scope]{
		Items: items, Total: int(total), HasNext: int64(offset)+int64(len(items)) < total, HasPrevious: offset > 0,
	}, nil
}
