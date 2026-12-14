package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Env is what the operations run with. A write runs on the primary pool of Pools; a read
// runs on the pool its declared read target picks.
type Env struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// readPool returns the pool a read declared as target runs on. A read that has to see the
// writes of the requesting user or the permission changes needs the write positions of
// the request (requestctx); a request that has none reads from the primary.
func (e Env) readPool(ctx context.Context, target db.ReadTarget) *pgxpool.Pool {
	if target == db.ReadPrimary {
		return e.Pools.Primary()
	}
	p, ok := requestctx.WritePositionsFrom(ctx)
	if !ok {
		return e.Pools.Primary()
	}
	return e.Pools.Pick(target, db.Positions{User: db.LSN(p.User), Permission: db.LSN(p.Permission)})
}

// Granted is what the gate allowed, passed to the body: the scopes of a ScopeRequirement,
// or the parents that passed a ScopeEachRequirement.
type Granted struct {
	Scopes []entity.RuntimeID
}

// Readable is the entities on the other side of the rows that the acting user may read: all
// of them for a user that passes every decision, else the ones in IDs.
type Readable struct {
	All bool
	IDs []entity.RuntimeID
}

// Writer is one write: what it asks the gate and the body that reads, calls the rules and
// writes. An error of the body is a failure.
type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}

// AuditTargeter is implemented by a Writer that learns the entities of its audit entry from
// its result, as a create does.
type AuditTargeter[T any] interface {
	AuditTargets(v T) []entity.RuntimeID
}

// AuditDetailer is implemented by a Writer whose target is not an entity id, such as a
// global operation on a name. The detail is added to the description of every entry of the
// run: success, refusal and failure.
type AuditDetailer interface {
	AuditDetail() string
}

// Reader is one read: what it asks the gate, the pool it reads from and the body.
type Reader[T any] interface {
	Requirement() rbac.Requirement
	ReadTarget() db.ReadTarget
	Read(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}

// BulkWriter is a partial bulk write: the items in request order, the targets of each item the
// gate decides and the body of one item.
type BulkWriter[K comparable, T any] interface {
	Requirement() rbac.BulkRequirement
	Items() []K
	Targets(item K) []entity.RuntimeID
	Write(ctx context.Context, tx pgx.Tx, item K) (T, error)
}

// BulkReader is a partial bulk read, like BulkWriter.
type BulkReader[K comparable, T any] interface {
	Requirement() rbac.BulkRequirement
	ReadTarget() db.ReadTarget
	Items() []K
	Targets(item K) []entity.RuntimeID
	Read(ctx context.Context, tx pgx.Tx, item K) (T, error)
}

// NestedReader reads the rows under several parents, such as the relations of a list of
// domains.
type NestedReader[I ID, T any] interface {
	Requirement() rbac.NestedRequirement
	ReadTarget() db.ReadTarget
	// Parents are the parents in request order.
	Parents() []I
	// Targets returns the entities on the other side of the rows under parents. It is not
	// called for no allowed parent or for an acting user that passes every decision.
	Targets(ctx context.Context, tx pgx.Tx, parents []I) ([]entity.RuntimeID, error)
	// Read returns one answer per parent of parents, in order, from the rows whose end is
	// readable.
	Read(ctx context.Context, tx pgx.Tx, parents []I, readable Readable) ([]T, error)
}

// ScopeEachReader reads a list under each of several parents, each decided as a scope
// (rbac.ScopeEachRequirement).
type ScopeEachReader[I ID, T any] interface {
	Requirement() rbac.ScopeEachRequirement
	ReadTarget() db.ReadTarget
	// Parents are the parents in request order.
	Parents() []I
	// Empty is the list of a parent in which the acting user may not read.
	Empty(parent I) T
	// Read returns one answer per scope of g.Scopes, in order. The conditions of the
	// read come from g.Scopes only: they are the parents the gate passed.
	Read(ctx context.Context, tx pgx.Tx, g Granted) ([]T, error)
}

// ID is the id type of an entity.
type ID interface {
	comparable
	Runtime() entity.RuntimeID
}
