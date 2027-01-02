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
	// Stale means the store operation found no row that is in the state the transition
	// leaves, meets its condition and does not meet the condition of an earlier Step of the
	// same (From, Desired). The loop handles it as a success.
	Stale ResultKind = "stale"
	// Retry means the transition cannot run yet and the store operation wrote its failure
	// row with the transition. The target is tried again after the backoff.
	Retry ResultKind = "retry"
	// Wait means the transition waits for other work, such as the children of the target,
	// and the store operation wrote nothing. The target is tried again on a wake-up or the
	// poll, with no backoff.
	Wait ResultKind = "wait"
	// Applied is the result of an Action whose operation changed values in the database that
	// a Step or an Action of the type reads, so the next one can follow at once. It moves no
	// row. The loop wakes the scans of the type, as it does for the Done of a Step. An
	// operation that only requested an external operation returns Done, which wakes nothing.
	Applied ResultKind = "applied"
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
//
// Steps of one (From, Desired) are in priority order, told apart by Phase, and their
// conditions are in the Candidates and the store operation of each. The condition is read
// again in the transaction of the transition: the operation checks `state = From`, the
// condition of the transition and that the row does not meet the condition of an earlier Step
// of the same (From, Desired), and a row that fails a check is Stale. The loop does not
// decide it outside the transaction. The operation locks the row first and reads the
// condition in separate statements after the lock: one statement that locks and reads the
// other tables would read them as of before the wait for the lock.
type Step[S, D ~string] interface {
	Transition() worker.Transition[S, D]
	// Candidates returns at most limit targets in From with Desired that meet the condition
	// of the Step and no condition of an earlier Step of the same (From, Desired), so a
	// later Step does not run while an earlier one waits for its retry. It leaves out a
	// target whose last failure row of the phase of the Step has a next attempt time,
	// computed from updated_at and attempts with b, that has not come. The last failure row
	// is the last row of the phase after the last state change of the target (a row whose
	// from_state and to_state differ); a failure of another phase does not delay it. A Step
	// that can return Wait leaves out a target whose wait condition still holds.
	Candidates(ctx context.Context, b Backoff, limit int) ([]entity.RuntimeID, error)
	// Apply applies the transition to rows, which are in From with Desired, and returns one
	// Result for each row in the same order. An error means the operation did not commit.
	Apply(ctx context.Context, rows []worker.Row[S, D]) ([]Result, error)
}

// Action starts an external operation in a state, or changes values in the database that a
// Step or an Action reads, and changes no state. The result of an external operation comes
// back as an observation, and a Step reads it to decide the next transition. An Action runs
// in its state whether or not a Step has a transition from it, with its own Candidates, so a
// state that a Step leaves can still start an operation.
type Action[S, D ~string] interface {
	// Phase names the Action. It is the phase of its failure rows, so its retry interval
	// grows apart from the others. It differs from the phase of every Step that leaves its
	// state and of every other Action of the state.
	Phase() string
	// State is the state in which the Action runs, with any desired state.
	State() S
	// Candidates returns at most limit targets in State that need the operation: the
	// operation has no registration row, it is registered but has no first report, or its
	// observation is one the spec says to request again. It leaves out the targets in skip
	// before it applies limit, a target whose error the Action gave up on (stored as an
	// observation), and a target whose last failure row of this phase has a next attempt
	// time, computed from updated_at and attempts with b, that has not come.
	//
	// skip are the targets the Action returned Done or Applied for within
	// Options.PollInterval, which the worker keeps in memory. The request is idempotent, so a
	// worker that starts or takes the lease asks once more.
	Candidates(ctx context.Context, b Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error)
	// Apply runs the operation for rows, which are in State, and returns one Result for each
	// row in the same order. Done: the external operation is registered and requested, which
	// wakes nothing. Applied: values in the database that a Step or an Action reads changed,
	// which wakes the scans of the type; return it only when a value really changed, and the
	// value must not make the Action's own condition hold again. Stale: no row is in State.
	// Retry: the request failed and the store operation wrote the failure row. Wait: the operation waits for other work
	// and nothing was written. An error means the operation did not commit. Starting an
	// operation twice has no effect.
	//
	// An error the Action gives up on is stored as an observation of the operation: in its
	// runtime_objects row, the observed state, and the error code and message of the
	// observation. Candidates leaves that target out, and the Action returns Applied, so the Step that reads it runs without the poll. After a failure the
	// operation wrote and then succeeded, it writes the completion row of its phase (a
	// success row with from_state equal to to_state), so the next failure counts from 1; that
	// row does not reset the other phases.
	Apply(ctx context.Context, rows []worker.Row[S, D]) ([]Result, error)
}

// LeaseStore keeps the leases.
type LeaseStore interface {
	// TryAcquire takes the lease name when it is free or expired; false means another holder has it.
	TryAcquire(ctx context.Context, name, holder string, ttl time.Duration) (worker.Lease, bool, error)
	// Renew extends the lease while its term is unchanged; false means the lease is lost.
	Renew(ctx context.Context, l worker.Lease, ttl time.Duration) (bool, error)
	// Release expires the lease: it keeps the row and sets expires_at to now, on the condition
	// of the holder and the term. The only rows of `leases` that are deleted are the expired
	// leases of the execution environments that no longer exist, so the term of a lease in use
	// only grows.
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
	// Workers is the number of work routines of each Step and Action. A Step whose
	// Transition is Ordered has none: its scan routine applies.
	Workers int
	// Batch is the most candidates one scan of a Step finds. The scan splits them among the
	// work routines of the Step, and each part is one Apply; the scan routine of an ordered
	// Step applies them as one part.
	Batch        int
	Backoff      Backoff
	PollInterval time.Duration
	// PollSlack is the step the time a target an Action left out comes back is rounded down to,
	// so targets asked for close together share a scan. It is less than PollInterval.
	PollSlack time.Duration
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
