package reconcile

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// ResultKind is the outcome of one Reconcile call.
type ResultKind string

const (
	// Done means the work is finished.
	Done ResultKind = "done"
	// Stale means the conditional update changed no row. The loop handles it as a success.
	Stale ResultKind = "stale"
	// Retry means the loop records Result.Failure and tries again later.
	Retry ResultKind = "retry"
)

// Result is what Reconcile returns. Failure is set only for Retry.
type Result struct {
	Kind    ResultKind
	Failure worker.Failure
}

// Reconciler brings the rows of one entity type to their desired state.
type Reconciler interface {
	Type() entity.Type
	// Candidates returns at most limit targets, leaving out a row whose next attempt time
	// has not come.
	Candidates(ctx context.Context, l worker.Lease, limit int) ([]entity.RuntimeID, error)
	Reconcile(ctx context.Context, l worker.Lease, id entity.RuntimeID) (Result, error)
}

// LeaseStore keeps the leases.
type LeaseStore interface {
	// TryAcquire takes the lease name when it is free or expired; false means another holder has it.
	TryAcquire(ctx context.Context, name, holder string, ttl time.Duration) (worker.Lease, bool, error)
	// Renew extends the lease while its term is unchanged; false means the lease is lost.
	Renew(ctx context.Context, l worker.Lease, ttl time.Duration) (bool, error)
	Release(ctx context.Context, l worker.Lease) error
}

// Listener receives the wake-up notifications.
type Listener interface {
	// Listen uses a direct connection apart from the pool and sends a Notification with
	// Reconnected set after it connects again.
	Listen(ctx context.Context) (<-chan worker.Notification, error)
}

// RetryStore keeps the retry records.
type RetryStore interface {
	// RecordFailure increases the attempt count, sets the next attempt time and writes the
	// failure history row in one transaction, on the condition of the lease term.
	RecordFailure(ctx context.Context, l worker.Lease, r worker.RetryRecord) error
	// Clear removes the record of a target that succeeded, on the condition of the lease
	// term. When the term has changed it removes nothing.
	Clear(ctx context.Context, l worker.Lease, id entity.RuntimeID) error
}

// Options tunes one reconciler.
type Options struct {
	Workers      int
	Batch        int
	BackoffBase  time.Duration
	BackoffMax   time.Duration
	PollInterval time.Duration
}

// Registered is a reconciler with its Options.
type Registered struct {
	Reconciler Reconciler
	Options    Options
}

// Deps are the shared dependencies of the worker.
type Deps struct {
	Leases   LeaseStore
	Listener Listener
	Retries  RetryStore
}

// Config is the setting of the whole worker.
type Config struct {
	Holder   string
	LeaseTTL time.Duration
}
