// Package capability holds the operation groups the API calls a store through. An API
// interface of an entity embeds the groups the entity offers, and a relation has its own
// store. An operation that names its targets by id has its single and partial bulk forms
// in the same group. A scoped operation takes the scopes as an argument, and a global one
// takes none.
package capability

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Getter reads entities by id.
type Getter[I comparable, T any] interface {
	Get(ctx context.Context, id I) (T, error)
	BulkGet(ctx context.Context, ids []I) (query.Partial[I, T], error)
}

// Creator creates an entity from the input C.
type Creator[C, T any] interface {
	Create(ctx context.Context, in C) (T, error)
}

// Updater updates entities with the input U; B is an item of the partial bulk update.
type Updater[I comparable, U, B, T any] interface {
	Update(ctx context.Context, id I, in U) (T, error)
	PartialBulkUpdate(ctx context.Context, items []B) (query.Partial[I, T], error)
}

// SoftDeleter soft deletes and restores entities.
type SoftDeleter[I comparable, T any] interface {
	SoftDelete(ctx context.Context, id I) (T, error)
	Restore(ctx context.Context, id I) (T, error)
	PartialBulkSoftDelete(ctx context.Context, ids []I) (query.Partial[I, T], error)
	PartialBulkRestore(ctx context.Context, ids []I) (query.Partial[I, T], error)
}

// Purger requests the purge of entities.
type Purger[I comparable, T any] interface {
	Purge(ctx context.Context, id I) (T, error)
	PartialBulkPurge(ctx context.Context, ids []I) (query.Partial[I, T], error)
}

// ExtensionSwitcher lists the entity extensions of an entity kind and enables and disables
// them (BEP-1096). The list leaves out a disabled entity extension for a user and shows every
// one with its enabled state to a superadmin. Enable and disable are global operations; a
// repeat of one is not an error, and a name that is not registered is NotFound.
type ExtensionSwitcher interface {
	ListExtensions(ctx context.Context) ([]entityext.Description, error)
	EnableExtension(ctx context.Context, name entityext.Name) (entityext.Description, error)
	DisableExtension(ctx context.Context, name entityext.Name) (entityext.Description, error)
}

// Linker links and unlinks the pairs of a relation R and reads them.
type Linker[R comparable] interface {
	Link(ctx context.Context, item R) (R, error)
	Unlink(ctx context.Context, item R) (R, error)
	BulkGet(ctx context.Context, items []R) (query.Partial[R, R], error)
	PartialBulkLink(ctx context.Context, items []R) (query.Partial[R, R], error)
	PartialBulkUnlink(ctx context.Context, items []R) (query.Partial[R, R], error)
}

// GlobalOffsetSearcher searches every row by offset.
type GlobalOffsetSearcher[In query.OffsetInput, T any] interface {
	GlobalSearch(ctx context.Context, in In) (query.Result[T], error)
}

// ScopedOffsetSearcher searches the rows within the scopes by offset.
type ScopedOffsetSearcher[S query.Scope, In query.OffsetInput, T any] interface {
	ScopedSearch(ctx context.Context, scopes []S, in In) (query.Result[T], error)
}

// ParentLister reads the rows under one parent, the list field of a parent entity. A parent
// scope in which the acting user lacks the READ of the child type has an empty page, not an
// error.
type ParentLister[S query.Scope, In query.OffsetInput, T any] interface {
	ListUnder(ctx context.Context, parent S, in In) (query.Result[T], error)
}

// GlobalCursorSearcher searches every row after a cursor; P is the page.
type GlobalCursorSearcher[In query.CursorInput, P any] interface {
	GlobalCursorSearch(ctx context.Context, in In) (P, error)
}

// ScopedCursorSearcher searches the rows within the scopes after a cursor.
type ScopedCursorSearcher[S query.Scope, In query.CursorInput, P any] interface {
	ScopedCursorSearch(ctx context.Context, scopes []S, in In) (P, error)
}

// GlobalAggregator aggregates every row.
type GlobalAggregator[In any] interface {
	GlobalAggregate(ctx context.Context, in In) (query.AggregateResult, error)
}

// ScopedAggregator aggregates the rows within the scopes.
type ScopedAggregator[S query.Scope, In any] interface {
	ScopedAggregate(ctx context.Context, scopes []S, in In) (query.AggregateResult, error)
}

// GlobalExporter streams the rows of the global search of an input In to a sink as an export, with
// the gate of the search. A successful export records an audit entry.
type GlobalExporter[In, T any] interface {
	GlobalExport(ctx context.Context, in In, sink export.Sink[T]) error
}

// ScopedExporter streams the rows of the scoped search of an input In within the scopes to a sink
// as an export, with the gate of the search.
type ScopedExporter[S query.Scope, In, T any] interface {
	ScopedExport(ctx context.Context, scopes []S, in In, sink export.Sink[T]) error
}
