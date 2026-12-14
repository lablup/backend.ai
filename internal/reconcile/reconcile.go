package reconcile

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// ResultKind is the kind of a Result.
type ResultKind string

const (
	// Done means the work is finished.
	Done ResultKind = "done"
	// Stale means the store operation found no row in the state the transition leaves. The
	// loop handles it as a success.
	Stale ResultKind = "stale"
	// Retry means the transition cannot run yet and the store operation wrote its failure
	// row with the transition. The target is tried again after the backoff.
	Retry ResultKind = "retry"
	// Wait means the transition waits for other work, such as the children of the target,
	// and the store operation wrote nothing. The target is tried again on a wake-up or the
	// poll, with no backoff.
	Wait ResultKind = "wait"
)

// Result is what a Step returns for one row.
type Result struct {
	Kind ResultKind
}

// Machine groups the Steps of one entity type that has a state and a desired state. The
// assembly registers it with Register.
type Machine[S, D ~string] interface {
	Type() entity.Type
	// Current reads the rows of ids at once. An id with no row is left out.
	Current(ctx context.Context, ids []entity.RuntimeID) ([]worker.Row[S, D], error)
	Steps() []Step[S, D]
}

// Step is one transition of a Machine. It runs one store operation for rows and decides the
// result of each row from the facts the operation returns. The operation writes the state
// rows of the changes and of the failures in its transaction; the Step gives it the failure
// of each fact that stops a row.
type Step[S, D ~string] interface {
	Transition() worker.Transition[S, D]
	// Candidates returns at most limit targets in From with Desired. It leaves out a target
	// whose last failure row has From as from_state and whose next attempt time, computed
	// from updated_at and attempts with b, has not come. A Step that can return Wait leaves
	// out a target whose wait condition still holds.
	Candidates(ctx context.Context, b Backoff, limit int) ([]entity.RuntimeID, error)
	// Apply applies the transition to rows, which are in From with Desired, and returns one
	// Result for each row in the same order. An error means the operation did not commit.
	Apply(ctx context.Context, rows []worker.Row[S, D]) ([]Result, error)
}

// LeaseStore keeps the leases.
type LeaseStore interface {
	// TryAcquire takes the lease name when it is free or expired; false means another holder has it.
	TryAcquire(ctx context.Context, name, holder string, ttl time.Duration) (worker.Lease, bool, error)
	// Renew extends the lease while its term is unchanged; false means the lease is lost.
	Renew(ctx context.Context, l worker.Lease, ttl time.Duration) (bool, error)
	// Release expires the lease: it keeps the row and sets expires_at to now, on the condition
	// of the holder and the term. A row is never deleted, so the term only grows.
	Release(ctx context.Context, l worker.Lease) error
}

// FailureStore records the failures the loop finds: the rows of a Step whose Apply returned
// an error or panicked, and so did not commit, and the rows of a Step that returned a
// result count other than its rows or an unknown result kind.
type FailureStore interface {
	// RecordFailures writes the failure rows of rs in one transaction of its own. A repeated
	// failure raises attempts of the last failure row instead of adding a row.
	RecordFailures(ctx context.Context, rs []worker.FailureRecord) error
}

// Backoff is the interval before the next attempt after a failure: Base doubled for each
// attempt after the first, at most Max.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}

// Options tunes the Machine of one entity type. Each Step has its own scan and work
// routines with these values.
type Options struct {
	// Workers is the number of work routines of each Step.
	Workers int
	// Batch is the most candidates one scan of a Step finds. The scan splits them among the
	// work routines of the Step, and each part is one Apply.
	Batch        int
	Backoff      Backoff
	PollInterval time.Duration
	// ScanGap is the wait after a wake-up or the poll before the next scan.
	ScanGap time.Duration
}

// Deps are the shared dependencies of the worker.
type Deps struct {
	Leases LeaseStore
	// Notifications are the wake-up notifications. The listener that sends them runs apart
	// from the Worker and keeps sending while the lease is held by another server.
	Notifications <-chan worker.Notification
	Failures      FailureStore
	Clock         Clock
}

// Config is the setting of the whole worker.
type Config struct {
	Holder   string
	LeaseTTL time.Duration
	// AcquireDelay is the wait before acquiring a lease for each lease this server holds or
	// is acquiring, so of servers that try at the same time the one that holds fewer leases
	// tends to acquire first. Zero does not wait.
	AcquireDelay time.Duration
}
