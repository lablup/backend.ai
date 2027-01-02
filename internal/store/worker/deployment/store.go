package workerdeployment

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/replicaallocation"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

// Sessions makes and ends the sessions of the replicas. The functions run in the transaction
// of the caller.
type Sessions interface {
	// Create makes the session of a replica. A request the rules of the session creation
	// refuse returns a SessionResult with Rejected set and no error.
	Create(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (deployment.SessionResult, error)
	// Terminate requests the termination of the sessions; force ends them without waiting
	// for the agents.
	Terminate(ctx context.Context, tx pgx.Tx, ids []entity.SessionID, force bool) error
}

// ReplicaContents makes the content of the container of a replica an environment runs, in the
// transaction of the caller.
type ReplicaContents interface {
	Container(ctx context.Context, tx pgx.Tx, id entity.DeploymentID, in deployment.ReplicaSession) (deployment.ContainerResult, error)
	// CheckReplicas says why the usage limits do not allow a number of replicas, empty when they
	// do. It locks what the limit checks of the sessions lock until the transaction ends.
	CheckReplicas(ctx context.Context, tx pgx.Tx, in deployment.ReplicaCheck) (string, error)
}

// Environments tells which execution environments place their replicas, false while the
// registered ones are not read yet, and which registered ones have no runtime, as the
// connection to them could not be made; `environment.Registry` implements it.
type Environments interface {
	PlacingEnvironments() ([]entity.ExecutionEnvironmentID, bool)
	UnbuiltEnvironments() []entity.ExecutionEnvironmentID
}

// Metrics reads the value of a metric preset for a deployment.
type Metrics interface {
	// Value returns the first value of the preset for the deployment. A reading with no value
	// and no failure means the metric has none. A failure keeps the replica count of the
	// deployment and its reason is the reason in its history.
	Value(ctx context.Context, preset metricpreset.MetricPreset, id entity.DeploymentID) deployment.MetricReading
}

// Collaborators are the objects the store calls outside the database. Sessions is required;
// the Action that needs Metrics is served only when it is set.
type Collaborators struct {
	Sessions Sessions
	Metrics  Metrics
	// Contents and Environments run replica groups on the environments that place their
	// replicas. Without them every group gets a session for each replica.
	Contents     ReplicaContents
	Environments Environments
}

// defaultApplyRecheck is the default of Options.ApplyRecheck.
const defaultApplyRecheck = time.Minute

// defaultApplyCallTimeout is the default of Options.ApplyCallTimeout.
const defaultApplyCallTimeout = 10 * time.Second

// The defaults of Options.ApplyBackoff, those of the Machines of the worker.
const (
	defaultApplyBackoffBase = time.Second
	defaultApplyBackoffMax  = 5 * time.Minute
)

// defaultLabelGiveUp is the default of Options.LabelGiveUp.
const defaultLabelGiveUp = 10 * time.Minute

// defaultLabelTimeout is the default of Options.LabelTimeout: a write is a read and a patch of
// one Pod, which a reachable API server answers far sooner.
const defaultLabelTimeout = 10 * time.Second

// defaultAddressTimeout is the default of Options.AddressTimeout: a write is a few reads and
// writes of the objects of one address.
const defaultAddressTimeout = 10 * time.Second

// defaultAddressRecheck is the default of Options.AddressRecheck. It is under the default poll
// interval, so that the poll after a write finds the frontend due and not one poll later.
const defaultAddressRecheck = 45 * time.Second

// labelHoldTimeouts is how many label timeouts an unconfirmed write of a label keeps the other
// label from the replica, running or terminating: the call ends within one, and the other is
// margin.
const labelHoldTimeouts = 2

// Options tunes the Store.
type Options struct {
	// LabelGiveUp is how long the traffic label of a terminating replica may keep failing
	// before the replica ends without it. Zero means 10m.
	LabelGiveUp time.Duration
	// LabelTimeout is the most one write of a traffic label may take. Zero means 10s.
	LabelTimeout time.Duration
	// AddressTimeout is the most the requests of one write of an address may take. Zero means
	// 10s.
	AddressTimeout time.Duration
	// AddressRecheck is how long a written address the cluster has not answered for, or one that
	// is held, is not read again unless it is pended. Zero means the default.
	AddressRecheck time.Duration
	// ApplyRecheck is how long an applied replica group is not applied again unless something
	// changed. Zero means 1m.
	ApplyRecheck time.Duration
	// ApplyBackoff is the backoff of the apply Action, the one its candidates are chosen with:
	// a plan reads with it whether a refused increase is due again. Zero means 1s up to 5m.
	ApplyBackoff deployment.Backoff
	// ObservationLease is the lease of the job that observes the replica groups, and Holder the
	// name of this server in it: a report written after the lease passed to another server is not
	// kept. With an empty Holder the lease is not read.
	ObservationLease string
	Holder           string
	// ApplyCallTimeout is the call timeout of the apply Action. After the number of an environment
	// was lowered, its ready replicas end no session until a report asked past it. Zero means 10s.
	ApplyCallTimeout time.Duration
	// WithdrawWait is how long after an unanswered call to apply a group of sessions a rejection
	// deletes it. Zero means twice ApplyCallTimeout.
	WithdrawWait time.Duration
}

// Store runs the transitions of the deployments, the replica groups and the replicas. Build it
// with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	graph   *graph.Writer
	objects *runtimeobject.Writer
	history *history.Writer
	claim   *ingressclaim.Writer
	// allocations writes what the replicas without a session hold.
	allocations *replicaallocation.Writer
	wake        *wakeup.Notifier
	collab      Collaborators
	// labelGiveUp is Options.LabelGiveUp.
	labelGiveUp time.Duration
	// labelTimeout is Options.LabelTimeout.
	labelTimeout time.Duration
	// addressTimeout is Options.AddressTimeout.
	addressTimeout time.Duration
	// addressRecheck is Options.AddressRecheck.
	addressRecheck time.Duration
	// applyRecheck is Options.ApplyRecheck.
	applyRecheck time.Duration
	// applyBackoff is Options.ApplyBackoff.
	applyBackoff deployment.Backoff
	// observer names this process in the reports it writes to the marks.
	observer string
	// observationLease and holder are Options.ObservationLease and Options.Holder.
	observationLease, holder string
	// applyCallTimeout is Options.ApplyCallTimeout.
	applyCallTimeout time.Duration
	// withdrawWait is Options.WithdrawWait.
	withdrawWait time.Duration
	// addresses reads the frontends the URL of a deployment is picked from.
	addresses *ingressaddress.Reader
}

// New returns a Store on the primary pool.
func New(pool *pgxpool.Pool, wake *wakeup.Notifier, collab Collaborators, opts Options) (*Store, error) {
	switch {
	case pool == nil:
		return nil, errors.New("worker deployment store: pool is required")
	case wake == nil:
		return nil, errors.New("worker deployment store: wake-up notifier is required")
	case collab.Sessions == nil:
		return nil, errors.New("worker deployment store: the sessions collaborator is required")
	case opts.LabelGiveUp < 0:
		return nil, errors.New("worker deployment store: the label give up time is negative")
	case opts.LabelTimeout < 0:
		return nil, errors.New("worker deployment store: the label timeout is negative")
	case opts.AddressTimeout < 0:
		return nil, errors.New("worker deployment store: the address timeout is negative")
	case opts.ApplyRecheck < 0:
		return nil, errors.New("worker deployment store: the apply recheck time is negative")
	case opts.ApplyCallTimeout < 0:
		return nil, errors.New("worker deployment store: the apply call timeout is negative")
	case opts.WithdrawWait < 0:
		return nil, errors.New("worker deployment store: the withdraw wait is negative")
	case opts.AddressRecheck < 0:
		return nil, errors.New("worker deployment store: the address recheck time is negative")
	}
	if opts.ApplyRecheck == 0 {
		opts.ApplyRecheck = defaultApplyRecheck
	}
	if opts.ApplyBackoff == (deployment.Backoff{}) {
		opts.ApplyBackoff = deployment.Backoff{Base: defaultApplyBackoffBase, Max: defaultApplyBackoffMax}
	}
	if opts.ApplyCallTimeout == 0 {
		opts.ApplyCallTimeout = defaultApplyCallTimeout
	}
	if opts.WithdrawWait == 0 {
		opts.WithdrawWait = 2 * opts.ApplyCallTimeout
	}
	if opts.AddressRecheck == 0 {
		opts.AddressRecheck = defaultAddressRecheck
	}
	if opts.LabelGiveUp == 0 {
		opts.LabelGiveUp = defaultLabelGiveUp
	}
	if opts.LabelTimeout == 0 {
		opts.LabelTimeout = defaultLabelTimeout
	}
	if opts.AddressTimeout == 0 {
		opts.AddressTimeout = defaultAddressTimeout
	}
	observer, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("name the worker deployment store: %w", err)
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{
		pool: pool, q: sqlgen.New(), graph: graph.New(), objects: runtimeobject.New(), history: history.New(), claim: claim,
		wake: wake, collab: collab, labelGiveUp: opts.LabelGiveUp, labelTimeout: opts.LabelTimeout,
		addressTimeout: opts.AddressTimeout, addressRecheck: opts.AddressRecheck, addresses: ingressaddress.New(), applyRecheck: opts.ApplyRecheck, applyBackoff: opts.ApplyBackoff,
		allocations:  replicaallocation.New(),
		withdrawWait: opts.WithdrawWait, applyCallTimeout: opts.ApplyCallTimeout, observer: observer.String(),
		observationLease: opts.ObservationLease, holder: opts.Holder,
	}, nil
}

// HasMetrics reports whether the auto scaling Action has a metric source.
func (s *Store) HasMetrics() bool { return s.collab.Metrics != nil }

// scan is the arguments of the scan of a candidate query: the ids to check (all when nil),
// the targets to skip, the backoff and the limit. The check inside a transaction has no
// backoff.
type scan struct {
	ids  []uuid.UUID
	skip []uuid.UUID
	base float64
	max  float64
	lim  int32
	// after starts a scan past this id, for a query that is read in pages.
	after uuid.NullUUID
}

func candidates(ids []uuid.UUID, skip []uuid.UUID, b deployment.Backoff, limit int) scan {
	return scan{ids: ids, skip: skip, base: b.Base.Seconds(), max: b.Max.Seconds(), lim: lim(limit)}
}

func check(ids []uuid.UUID) scan {
	return scan{ids: ids, lim: lim(len(ids))}
}

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 {
	return int32(min(limit, math.MaxInt32))
}

func uuidsOf[K entity.Kind](ids []entity.ID[K]) []uuid.UUID {
	if ids == nil {
		return nil
	}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

func idsOf[K entity.Kind](ids []uuid.UUID) []entity.ID[K] {
	out := make([]entity.ID[K], 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.NewID[K](id))
	}
	return out
}

func deploymentUUIDs(ids []entity.DeploymentID) []uuid.UUID { return uuidsOf(ids) }

func groupUUIDs(ids []deployment.ReplicaGroupID) []uuid.UUID { return uuidsOf(ids) }

func replicaUUIDs(ids []deployment.ReplicaID) []uuid.UUID { return uuidsOf(ids) }

func groupIDs(ids []uuid.UUID) []deployment.ReplicaGroupID {
	return idsOf[deployment.ReplicaGroupKind](ids)
}

func replicaIDs(ids []uuid.UUID) []deployment.ReplicaID { return idsOf[deployment.ReplicaKind](ids) }

func deploymentType() entity.Type { return entity.DeploymentKind{}.Type() }

func groupType() entity.Type { return deployment.ReplicaGroupKind{}.Type() }

func replicaType() entity.Type { return deployment.ReplicaKind{}.Type() }

// sessionType is the type of the sessions the store makes and ends.
func sessionType() entity.Type { return entity.SessionKind{}.Type() }

// deploymentGroupType is the type of the groups, whose components wait for the state and the
// address of a deployment and for its replicas.
func deploymentGroupType() entity.Type { return deploymentgroup.Kind{}.Type() }

// notify marks the Machines of types after the commit: a write of one type is read by the
// Steps of the others.
func (s *Store) notify(types ...entity.Type) {
	for _, t := range types {
		s.wake.Notify(t)
	}
}

func stateChange(target entity.RuntimeID, from, to string) history.StateChange {
	return history.StateChange{Target: target, From: lifecycle.State(from), To: lifecycle.State(to)}
}

// withFailure marks a state change as a failure with its code and message.
func withFailure(c history.StateChange, code, message string) history.StateChange {
	c.Result = history.ResultFailure
	c.ErrorCode = code
	c.Message = message
	return c
}

// phaseKey is the state a phase ran in and its name: the key of its failure rows.
type phaseKey struct {
	state string
	phase string
}

func failure(target entity.RuntimeID, key phaseKey, code, message string) history.Failure {
	return history.Failure{Target: target, State: lifecycle.State(key.state), Phase: key.phase, ErrorCode: code, Message: message}
}

// completion is the success row of a phase that ends the count of its failures: from_state
// equal to to_state.
func completion(target entity.RuntimeID, key phaseKey) history.StateChange {
	c := stateChange(target, key.state, key.state)
	c.Phase = key.phase
	return c
}

func groupRuntimes(ids []uuid.UUID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range groupIDs(ids) {
		out = append(out, id.Runtime())
	}
	return out
}

func replicaRuntimes(ids []uuid.UUID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range replicaIDs(ids) {
		out = append(out, id.Runtime())
	}
	return out
}
