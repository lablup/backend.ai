// Package auditlogapi is what the REST tag audit-logs and the GraphQL resolvers of the audit
// log share: the interface of the operations they call, which the store implements.
package auditlogapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the audit log the API calls: the offset and the cursor searches of
// every target (a superadmin, a monitor, or a role with the global READ of the records) and of
// the target named, the aggregate and the scopes of one record.
type Ops interface {
	capability.GlobalOffsetSearcher[auditlog.SearchInput, auditlog.Record]
	capability.ScopedOffsetSearcher[auditlog.Target, auditlog.SearchInput, auditlog.Record]
	capability.GlobalCursorSearcher[auditlog.CursorSearchInput, auditlog.CursorPage]
	capability.GlobalExporter[auditlog.ExportInput, auditlog.Record]
	capability.ScopedExporter[auditlog.Target, auditlog.ExportInput, auditlog.Record]
	capability.ScopedCursorSearcher[auditlog.Target, auditlog.CursorSearchInput, auditlog.CursorPage]
	capability.GlobalAggregator[auditlog.AggregateInput]
	// SearchScopes reads one page of the scopes of a record, for a caller that reads one
	// candidate owner of the record or the records as a whole.
	SearchScopes(ctx context.Context, id entity.AuditLogID, page query.Page) (query.Result[auditlog.Scope], error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(auditlog.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
