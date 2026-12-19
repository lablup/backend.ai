package pipeline_test

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The adapters below let a test case give its body as a function. Store code implements the
// interfaces with its own types.

// bodyFn is the body of a test case.
type bodyFn[T any] func(ctx context.Context, tx pgx.Tx) (T, error)

// testWriter is a pipeline.Writer of a test case.
type testWriter[T any] struct {
	req  rbac.Requirement
	body bodyFn[T]
}

func (w testWriter[T]) Requirement() rbac.Requirement { return w.req }

func (w testWriter[T]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return w.body(ctx, tx)
}

// targetedWriter is a testWriter that names the entities of its entry from its result.
type targetedWriter[T any] struct {
	testWriter[T]
	targets func(T) []entity.RuntimeID
}

func (w targetedWriter[T]) AuditTargets(v T) []entity.RuntimeID { return w.targets(v) }

// detailedWriter is a testWriter that adds a detail to the description of its entries.
type detailedWriter[T any] struct {
	testWriter[T]
	detail string
}

func (w detailedWriter[T]) AuditDetail() string { return w.detail }

// testReader is a pipeline.Reader of a test case.
type testReader[T any] struct {
	req    rbac.Requirement
	target db.ReadTarget
	body   bodyFn[T]
}

func (r testReader[T]) Requirement() rbac.Requirement { return r.req }

func (r testReader[T]) ReadTarget() db.ReadTarget { return r.target }

func (r testReader[T]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (T, error) {
	return r.body(ctx, tx)
}

// testBulk is a pipeline.BulkWriter and a pipeline.BulkReader of a test case.
type testBulk[K comparable, T any] struct {
	req     rbac.BulkRequirement
	target  db.ReadTarget
	items   []K
	targets func(K) []entity.RuntimeID
	apply   func(ctx context.Context, tx pgx.Tx, item K) (T, error)
}

func (b testBulk[K, T]) Requirement() rbac.BulkRequirement { return b.req }

func (b testBulk[K, T]) ReadTarget() db.ReadTarget { return b.target }

func (b testBulk[K, T]) Items() []K { return b.items }

func (b testBulk[K, T]) Targets(item K) []entity.RuntimeID { return b.targets(item) }

func (b testBulk[K, T]) Write(ctx context.Context, tx pgx.Tx, item K) (T, error) {
	return b.apply(ctx, tx, item)
}

func (b testBulk[K, T]) Read(ctx context.Context, tx pgx.Tx, item K) (T, error) {
	return b.apply(ctx, tx, item)
}

// domainTargets is the targets of a bulk item that is one domain.
func domainTargets(id entity.DomainID) []entity.RuntimeID { return []entity.RuntimeID{id.Runtime()} }

func singleReq(id entity.DomainID) rbac.SingleRequirement {
	return rbac.SingleRequirement{Op: rbac.SingleOp{Operation: op()}, ID: id.Runtime()}
}

func globalReq() rbac.GlobalRequirement {
	return rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: op()}}
}

func bulkReq(kind rbac.BulkKind) rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: rbac.BulkOp{Operation: op()}, Kind: kind}
}

// ownWriter is a testWriter whose operation the user does for itself (pipeline.OwnActor).
type ownWriter[T any] struct{ testWriter[T] }

func (ownWriter[T]) OwnActor() {}
