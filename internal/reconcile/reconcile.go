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
	// Stale means the store operation found no row in the state the transition leaves, or
	// the lease term changed. The loop handles it as a success.
	Stale ResultKind = "stale"
	// Retry means the transition cannot run yet. The loop records Result.Failure through
	// FailureStore and tries again after the backoff.
	Retry ResultKind = "retry"
)

// Result is what a Step or an Action returns. Failure is set only for Retry.
type Result struct {
	Kind    ResultKind
	Failure worker.Failure
}

// Machine groups the Steps of one entity type that has a state and a desired state. The
// assembly registers it with Register.
type Machine[S, D ~string] interface {
	Type() entity.Type
	// Candidates returns at most limit targets with a request to handle. It leaves out a
	// target whose last failure row has the current state as from_state and whose next
	// attempt time, computed from updated_at and attempts with b, has not come.
	Candidates(ctx context.Context, b Backoff, limit int) ([]entity.RuntimeID, error)
	// Current reads the row; false means there is no row.
	Current(ctx context.Context, id entity.RuntimeID) (worker.Row[S, D], bool, error)
	Steps() []Step[S, D]
}

// Step is one transition of a Machine. It runs one store operation and decides the result
// from the fact the operation returns.
type Step[S, D ~string] interface {
	Transition() worker.Transition[S, D]
	Apply(ctx context.Context, l worker.Lease, row worker.Row[S, D]) (Result, error)
}

// Action starts the external work of a state. It does not wait for the work to finish.
type Action[S, D ~string] interface {
	Start(ctx context.Context, l worker.Lease, row worker.Row[S, D]) (Result, error)
}

// StateAction is the Action of one state.
type StateAction[S, D ~string] struct {
	State  S
	Action Action[S, D]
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

// Listener receives the wake-up notifications.
type Listener interface {
	// Listen uses a direct connection apart from the pool and sends a Notification with
	// Reconnected set after it connects again.
	Listen(ctx context.Context) (<-chan worker.Notification, error)
}

// FailureStore records the failures of the targets.
type FailureStore interface {
	// RecordFailure writes the failure row of the target in its own transaction, on the
	// condition of the lease term. A repeated failure raises attempts of the last failure
	// row instead of adding a row. False means the term changed and nothing was written.
	RecordFailure(ctx context.Context, l worker.Lease, r worker.FailureRecord) (bool, error)
}

// Backoff is the interval before the next attempt after a failure: Base doubled for each
// attempt after the first, at most Max.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}

// Options tunes the Machine of one entity type.
type Options struct {
	Workers      int
	Batch        int
	Backoff      Backoff
	PollInterval time.Duration
}

// Deps are the shared dependencies of the worker.
type Deps struct {
	Leases   LeaseStore
	Listener Listener
	Failures FailureStore
	Clock    Clock
}

// Config is the setting of the whole worker.
type Config struct {
	Holder   string
	LeaseTTL time.Duration
}
