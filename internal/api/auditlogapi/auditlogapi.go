// Package auditlogapi is what the REST tag audit-logs and the GraphQL resolvers of the audit
// log share: the interface of the operations they call, which the store implements.
package auditlogapi

import (
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Ops are the operations of the audit log the API calls: the offset and the cursor searches of
// every target (a superadmin, a monitor, or a role with the global READ of the records) and of
// the target named, and the aggregate.
type Ops interface {
	capability.GlobalOffsetSearcher[auditlog.SearchInput, auditlog.Record]
	capability.ScopedOffsetSearcher[auditlog.Target, auditlog.SearchInput, auditlog.Record]
	capability.GlobalCursorSearcher[auditlog.CursorSearchInput, auditlog.CursorPage]
	capability.ScopedCursorSearcher[auditlog.Target, auditlog.CursorSearchInput, auditlog.CursorPage]
	capability.GlobalAggregator[auditlog.AggregateInput]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(auditlog.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
