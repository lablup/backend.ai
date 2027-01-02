package workersession

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressaddress"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// maxExponent caps the exponent of the backoff, so a target that failed many times does not
// overflow the computation; 2^30 times any base is past every maximum.
const maxExponent = 30

const defaultAgentPage = 64

// The defaults of the Options of the app addresses, those of the deployments.
const (
	defaultAddressTimeout = 10 * time.Second
	defaultAddressRecheck = 45 * time.Second
)

// Options is the tunable values of New.
type Options struct {
	// AgentPage is the number of agents whose devices a placement and the scan of the sessions to
	// schedule read first, in the order of FindAgents; each next page is twice the one before,
	// until one fits. Zero means 64.
	AgentPage int
	// AddressTimeout is the most the requests of one write of an app address may take. Zero means
	// 10s.
	AddressTimeout time.Duration
	// AddressRecheck is how long a written address the cluster has not answered for, or one that
	// is held, is not read again unless it is pended. Zero means 45s, under the default poll
	// interval.
	AddressRecheck time.Duration
	// ReleaseGrace is how long after a kernel ended on its own its release waits while a log data
	// source is registered. Zero means no wait.
	ReleaseGrace time.Duration
}

// Row is the state and the desired state of one session.
type Row = worker.Row[session.State, session.DesiredState]

// KernelRow is the state of one kernel. A kernel has no desired state.
type KernelRow = worker.Row[session.KernelState, session.KernelDesired]

// Store runs the transitions of the sessions and of the kernels. Build it with New.
type Store struct {
	pool    *pgxpool.Pool
	q       *sqlgen.Queries
	history *history.Writer
	objects *runtimeobject.Writer
	// claim releases the ingress frontends of the sessions that end, pends those of the sessions
	// that run again and records what writing their addresses gave.
	claim   *ingressclaim.Writer
	wake    *wakeup.Notifier
	devices *devicecount.Store
	// usage reads what the replicas without a session hold against the limits.
	usage *replicausage.Reader
	// agentPage is Options.AgentPage.
	agentPage int
	// resume is where the next scan of the sessions to schedule goes on after the first page, nil
	// when the last one reached its end or filled its limit.
	resume atomic.Pointer[scheduleCursor]
	// addresses reads the public URLs of the dependencies of the components, and what a frontend
	// is written from.
	addresses *ingressaddress.Reader
	// components reads the variables of the components and decrypts their access tokens.
	components componentReader
	// addressTimeout and addressRecheck are those of Options.
	addressTimeout, addressRecheck time.Duration
	// releaseGrace is Options.ReleaseGrace.
	releaseGrace time.Duration
}

// New returns a Store on the primary pool. The notifier wakes the Machine of the other entity
// type after a commit.
func New(pool *pgxpool.Pool, wake *wakeup.Notifier, secrets *secret.Pool, o Options) (*Store, error) {
	switch {
	case pool == nil:
		return nil, errors.New("worker session store: pool is required")
	case wake == nil:
		return nil, errors.New("worker session store: wake-up notifier is required")
	case o.AgentPage < 0:
		return nil, fmt.Errorf("worker session store: agent page must not be negative: %d", o.AgentPage)
	case o.AddressTimeout < 0 || o.AddressRecheck < 0:
		return nil, errors.New("worker session store: a time of the app addresses is negative")
	case o.ReleaseGrace < 0:
		return nil, fmt.Errorf("worker session store: release grace must not be negative: %s", o.ReleaseGrace)
	}
	if o.AgentPage == 0 {
		o.AgentPage = defaultAgentPage
	}
	o.AddressTimeout = cmp.Or(o.AddressTimeout, defaultAddressTimeout)
	o.AddressRecheck = cmp.Or(o.AddressRecheck, defaultAddressRecheck)
	token, err := secretcol.NewRowBound(secrets, schema.DeploymentGroupDependenciesToken)
	if err != nil {
		return nil, fmt.Errorf("worker session store: %w", err)
	}
	claim, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	if err != nil {
		return nil, fmt.Errorf("worker session store: %w", err)
	}
	q, addresses := sqlgen.New(), ingressaddress.New()
	components := componentReader{q: q, token: token, addresses: addresses}
	return &Store{pool: pool, q: q, components: components, history: history.New(), objects: runtimeobject.New(), claim: claim, wake: wake, usage: replicausage.New(), devices: devicecount.New(), agentPage: o.AgentPage, addresses: addresses,
		addressTimeout: o.AddressTimeout, addressRecheck: o.AddressRecheck, releaseGrace: o.ReleaseGrace}, nil
}

// Current returns the rows of the sessions of ids that exist.
func (s *Store) Current(ctx context.Context, ids []entity.SessionID) ([]Row, error) {
	rows, err := s.q.Current(ctx, s.pool, sessionUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the sessions: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{ID: r.ID.Runtime(), State: session.State(r.State), Desired: session.DesiredState(r.DesiredState)})
	}
	return out, nil
}

// CurrentKernels returns the rows of the kernels of ids that exist.
func (s *Store) CurrentKernels(ctx context.Context, ids []entity.KernelID) ([]KernelRow, error) {
	rows, err := s.q.KernelCurrent(ctx, s.pool, kernelUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the kernels: %w", err)
	}
	out := make([]KernelRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, KernelRow{ID: kernelTarget(r.ID), State: session.KernelState(r.State)})
	}
	return out, nil
}

func sessionUUIDs(ids []entity.SessionID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

func kernelUUIDs(ids []entity.KernelID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.UUID())
	}
	return out
}

func kernelIDs(ids []uuid.UUID) []entity.KernelID {
	out := make([]entity.KernelID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.NewFieldID[entity.KernelKind](id))
	}
	return out
}

// kernelTarget is the target of the history row and the wake-up of a kernel.
func kernelTarget(id uuid.UUID) entity.RuntimeID {
	return entity.RuntimeID{Type: entity.KernelKind{}.FieldType(), UUID: id}
}

func kernelName(id uuid.UUID) string { return id.String() }

func nullUUID[T interface{ UUID() uuid.UUID }](id *T) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: (*id).UUID(), Valid: true}
}

func sessionState(s session.State) lifecycle.State { return lifecycle.State(s) }

func kernelState(s session.KernelState) lifecycle.State { return lifecycle.State(s) }

// inTx runs fn in a transaction, and wakes the Machine of the session and of the kernel after
// the commit when fn says it changed rows the other one reads.
func (s *Store) inTx(ctx context.Context, fn func(tx pgx.Tx) (wakes []entity.Type, err error)) error {
	var wakes []entity.Type
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		wakes, err = fn(tx)
		return err
	})
	if err != nil {
		return err
	}
	for _, t := range wakes {
		s.wake.Notify(t)
	}
	return nil
}

func sessionType() entity.Type { return session.Type() }

func kernelType() entity.Type { return entity.KernelKind{}.FieldType() }
