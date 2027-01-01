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
	// Deadlock is how a write that ends in a deadlock runs again. The zero value is the default.
	Deadlock DeadlockOptions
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

// Readable is the entities the acting user may read: the entities on the other side of the
// rows (ReadNested), the rows themselves (ReadReadable) or the entities of a query of an outside
// store (Authorize). All of them for a user that passes every decision, or the requirement of
// Authorize, else the ones in IDs.
type Readable struct {
	All bool
	IDs []entity.RuntimeID
	// Second is what is readable of the second type of a SecondAuthorizer, nil otherwise.
	Second *Readable
}

// Writer is one write: what it asks the gate and the body that reads, calls the rules and
// writes. An error of the body is a failure. A write that ends in a deadlock runs again in a new
// transaction, so every body of a write may run more than once: it keeps nothing of an earlier
// run and does nothing outside the transaction.
type Writer[T any] interface {
	Requirement() rbac.Requirement
	Write(ctx context.Context, tx pgx.Tx, g Granted) (T, error)
}

// AuditTargeter is implemented by a Writer that learns the entities of its audit entry from
// its result, as a create does.
type AuditTargeter[T any] interface {
	AuditTargets(v T) []entity.RuntimeID
}

// BulkAuditTargeter is implemented by a BulkWriter that learns the entities of the audit entry
// of an item from its result, as AuditTargeter does for a single write.
type BulkAuditTargeter[K comparable, T any] interface {
	AuditTargets(item K, v T) []entity.RuntimeID
}

// AuditDetailer is implemented by a Writer whose target is not an entity id, such as a
// global operation on a name. The detail is added to the description of every entry of the
// run: success, refusal and failure.
type AuditDetailer interface {
	AuditDetail() string
}

// ItemAuditDetailer is implemented by a BulkWriter whose items are not named by an entity id.
// The detail of an item is added to the description of the entry of that item, success,
// refusal and failure, after the detail of AuditDetailer when the writer has one.
type ItemAuditDetailer[K comparable] interface {
	AuditItemDetail(item K) string
}

// Referencer is implemented by a Writer or Reader whose operation also refers to other
// entities or has a step only some roles may take: the READ of the image of a session, the
// superadmin gate of one field of an update. The requirements are decided after the main one
// in the same step and the same transaction, and every one must pass: the error of the first
// that does not is the error of the operation, and an audit entry records it as a refusal.
// A requirement is a Single, Global, Scope, Relation, Superadmin or AnyOf requirement; a
// field requirement is invalid input. The audit entry names the targets of the main
// requirement only. A bulk operation has no references.
type Referencer interface {
	References() []rbac.Requirement
}

// OwnActor is implemented by a Writer whose operation the user does for itself: the TOTP key of
// the user. A request that runs as another user than its requester is refused in the gate step,
// before the requirement is decided, with a Forbidden error and the audit entry of a refusal
// (`denied`) for the operation of the writer.
type OwnActor interface {
	OwnActor()
}

// LoginSessionOnly is implemented by a Writer that only a request authenticated by a login
// session may run. A request of any other method, the unknown one included, is refused in the
// gate step, after OwnActor, with a Forbidden error and the audit entry of a refusal.
type LoginSessionOnly interface {
	LoginSessionOnly()
}

// OwnRowsOnly is implemented by a Writer of a rbac.FieldOwnerRequirement whose rows only their
// owner reaches, whatever the role of the user. An owner other than the acting user, a row that
// does not exist and a refusal of the bit are the same Forbidden error, with the audit entry of a
// refusal.
type OwnRowsOnly interface {
	OwnRowsOnly()
}

// FieldOwnerResolver is implemented by a Writer or Reader of a rbac.FieldOwnerRequirement.
type FieldOwnerResolver interface {
	// FieldOwners returns the entity that owns each field row the request names, in the
	// transaction of the operation and before the gate. A row that does not exist is an
	// errcode.NotFound error. A request that names no row returns no owner, which is invalid
	// input.
	FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error)
}

// BulkFieldOwnerResolver is implemented by a BulkWriter or BulkReader of rbac.BulkFieldOwners.
type BulkFieldOwnerResolver[K comparable] interface {
	// FieldOwners returns the owner of each item, in item order, in the transaction of the
	// operation. A row that does not exist has the zero entity.RuntimeID: the item fails as a
	// refused one does, and a superadmin, who passes every decision, gets the miss of the body.
	FieldOwners(ctx context.Context, tx pgx.Tx, items []K) ([]entity.RuntimeID, error)
}

// Public is what a PublicReader may read: the public scope.
type Public struct {
	// Scope is the public singleton (rbacstore.Gate.PublicID).
	Scope entity.RuntimeID
}

// PublicReader is a read with no gate decision that needs no actor. It is one of:
//   - a read of what the public scope holds for a caller that has no identity, such as a read
//     before the login. An entity store reads rows through PublicSearch, which fixes the public
//     scope in the statement; it implements PublicReader itself only for a read that is not a
//     search of rows.
//   - a read of the server with no acting user (the check of a login block, the credential of a
//     user token, the entity extension states).
//   - a read before an operation that names its requirement or references, or the check of a
//     manager command before its seed.
type PublicReader[T any] interface {
	// Operation is a READ. The error of the read names it.
	Operation() rbac.Operation
	ReadTarget() db.ReadTarget
	// Read runs in a read-only transaction. A read that answers the request returns rows of the
	// public scope only: its conditions come from public.Scope and from nothing the caller sent.
	// A read of the server reads by the keys it is given; its rows are not the answer of the
	// request and it reads the primary (db.ReadPrimary).
	// The exception is the metric targets a collector reads after proving itself with its
	// component token: they answer agents and kernels outside the public scope.
	Read(ctx context.Context, tx pgx.Tx, public Public) (T, error)
}

// SignedInReader reads rows every signed-in user may read, such as a catalog with no
// permission type. There is no gate decision.
type SignedInReader[T any] interface {
	// Operation is a READ. The error of the read names it.
	Operation() rbac.Operation
	ReadTarget() db.ReadTarget
	// Read runs in a read-only transaction.
	Read(ctx context.Context, tx pgx.Tx) (T, error)
}

// SignedInBulkReader is a partial bulk read of the rows of a SignedInReader, one item at a
// time.
type SignedInBulkReader[K comparable, T any] interface {
	// Operation is a READ. The errors of the read name it.
	Operation() rbac.Operation
	ReadTarget() db.ReadTarget
	Items() []K
	Read(ctx context.Context, tx pgx.Tx, item K) (T, error)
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

// IDOrdered is implemented by a BulkWriter of field rows that a write that is not rerun (a
// worker) locks in the order of their ids: its items run in that order alone. A lock its body
// takes on an owner is not ordered, and a deadlock with a write of the owner ends by the rerun.
type IDOrdered interface {
	OrderByID()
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
