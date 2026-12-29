package standard

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Env is what the functions of the package share: the pipeline, the transition records and
// the wake-up. Graph is needed by PurgeNow and PartialBulkPurgeNow only.
type Env struct {
	Pipeline pipeline.Env
	History  *history.Writer
	Wakeup   Waker
	Graph    *graph.Writer
}

// Waker marks that the reconciler of an entity type has work. Notify returns at once.
type Waker interface {
	Notify(t entity.Type)
}

// Ops are the operations of the standard requests of an entity.
type Ops struct {
	Get, Update, SoftDelete, Restore, Purge                                                 rbac.SingleOp
	BulkGet, PartialBulkUpdate, PartialBulkSoftDelete, PartialBulkRestore, PartialBulkPurge rbac.BulkOp
}

// Rows reads the rows of an entity by id.
type Rows[I pipeline.ID, T any] interface {
	// Type is the entity type the errors name.
	Type() entity.Type
	Ops() Ops
	// ValidateIDs checks the ids of a partial bulk request.
	ValidateIDs(op errcode.Operation, ids []I) error
	// Read reads the row of id; a row that does not exist is NotFound with op.
	Read(ctx context.Context, tx pgx.Tx, id I, op errcode.Operation) (T, error)
}

// BulkRows is the optional part of Rows of an entity whose rows are read several at once:
// BulkGet reads the ids of a request with it, in statements that do not grow with their number.
type BulkRows[I pipeline.ID, T any] interface {
	Rows[I, T]
	// ReadMany reads the rows of ids, keyed by id. An id with no row is absent. An error of
	// the database names op.
	ReadMany(ctx context.Context, tx pgx.Tx, ids []I, op errcode.Operation) (map[I]T, error)
}

// Lifetime builds the statements of the lifetime requests of one row. Each returns Missing
// for a row that does not exist and Unchanged for a row that holds the asked value already.
// SoftDeleteRow changes only a ready row with no request, RestoreRow only a deleted row with
// no request, and RequestPurgeRow only a deleted row with no request: the transition record
// names those states as the start.
type Lifetime[I pipeline.ID, T any] interface {
	Rows[I, T]
	SoftDeleteRow(id I) row.Updater[T]
	RestoreRow(id I) row.Updater[T]
	RequestPurgeRow(id I) row.PurgeRequester[T]
}

// Immediate builds the immediate purge of an entity that has no state, so no soft delete,
// restore or purge request.
type Immediate[I pipeline.ID, T any] interface {
	Rows[I, T]
	// Lock reads the row of id and holds its lock until the end of the transaction. A row that
	// does not exist is NotFound with op.
	Lock(ctx context.Context, tx pgx.Tx, id I, op errcode.Operation) (T, error)
	// PurgeRow builds the delete of the row, with its conflicts. A foreign key that names the
	// row makes the delete fail: wrap the error of the statement with
	// db.TranslateError(err, type, errcode.Purge) so the violation is a Conflict.
	PurgeRow(id I) row.Purger
}

// UpdateInput is the input of an update.
type UpdateInput interface {
	Validate() error
	// IsEmpty reports an input that changes no field.
	IsEmpty() bool
}

// UpdateItem is one row of an update and its input.
type UpdateItem[I pipeline.ID, U UpdateInput] interface {
	ItemID() I
	ItemInput() U
}

// Edit builds the update of one row. One whose update changes other entities too implements
// pipeline.AuditTargeter; it is then built for one update and names what the last run changed.
type Edit[I pipeline.ID, U UpdateInput, T any] interface {
	Rows[I, T]
	// Updatable checks that the row as read may be updated, for an input that changes nothing.
	Updatable(cur T) error
	UpdateRow(id I, in U) row.Updater[T]
}

// Searchable builds the search of an entity or a relation.
type Searchable[In query.OffsetInput, T any] interface {
	SearchOp() rbac.GlobalOp
	Searcher() *search.Searcher[T]
	// SearchQuery is the query of the input.
	SearchQuery(in In) (search.Query, error)
}

// Filler is implemented by the Searchable of an entity that has child tables. GlobalSearch
// calls Fill with the items of one page, and not for an empty page; Fill reads the children of
// all of them in one more query and sets them on the items in place, without changing their
// order or count. The Rows.Read of such an entity fills the children itself, since Get,
// BulkGet and ReadNested do not call Fill. Assert it in a test with a local var _ standard.Filler[T] = (*rows)(nil).
type Filler[T any] interface {
	Fill(ctx context.Context, tx pgx.Tx, items []T) error
}
