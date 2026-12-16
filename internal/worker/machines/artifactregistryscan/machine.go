package artifactregistryscanmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// DefaultTimeout is how long a scan may run before fail_scan fails it.
const DefaultTimeout = 30 * time.Minute

// Row is the state and the request of one scan.
type Row = worker.Row[artifactregistry.ScanState, artifactregistry.ScanDesiredState]

// Store is the store of the scan Machine (`store/worker/artifactregistryscan`).
type Store interface {
	Current(ctx context.Context, ids []uuid.UUID) ([]Row, error)
	BeginCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]uuid.UUID, error)
	FinishCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]uuid.UUID, error)
	FailCandidates(ctx context.Context, timeout time.Duration, w artifactregistry.Window) ([]uuid.UUID, error)
	StartCandidates(ctx context.Context, skip []uuid.UUID, w artifactregistry.Window) ([]uuid.UUID, error)
	Begin(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Finish(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	Fail(ctx context.Context, ids []uuid.UUID, timeout time.Duration) ([]uuid.UUID, error)
	Requests(ctx context.Context, ids []uuid.UUID) ([]artifactregistry.ScanRequest, error)
	RecordFailure(ctx context.Context, id uuid.UUID, f artifactregistry.Failure) error
}

// Proxy is the Storage Proxy as the scan Machine sees it. StartScan asks for the scan of a
// registry; asking twice for the same scan has no effect. The result comes back as the
// observation of the storage operation of the scan.
type Proxy interface {
	StartScan(ctx context.Context, req artifactregistry.ScanRequest) error
}

// Options tunes the Machine.
type Options struct {
	// Timeout is how long a running scan may go without a succeeded observation before
	// fail_scan fails it. Zero means DefaultTimeout.
	Timeout time.Duration
}

// Machine is the Machine of the artifact registry scan. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[artifactregistry.ScanState, artifactregistry.ScanDesiredState]
	acts  []reconcile.Action[artifactregistry.ScanState, artifactregistry.ScanDesiredState]
}

// New returns the Machine on store and proxy.
func New(store Store, proxy Proxy, opts Options) (*Machine, error) {
	switch {
	case store == nil:
		return nil, errors.New("artifact registry scan machine: store is required")
	case proxy == nil:
		return nil, errors.New("artifact registry scan machine: proxy is required")
	case opts.Timeout < 0:
		return nil, errors.New("artifact registry scan machine: timeout must not be negative")
	}
	if opts.Timeout == 0 {
		opts.Timeout = DefaultTimeout
	}
	m := &Machine{store: store}
	for _, t := range artifactregistry.ScanTransitions() {
		switch t.Phase {
		case artifactregistry.PhaseBeginScan:
			m.steps = append(m.steps, beginScan{store: store, t: t})
		case artifactregistry.PhaseFinishScan:
			m.steps = append(m.steps, finishScan{store: store, t: t})
		case artifactregistry.PhaseFailScan:
			m.steps = append(m.steps, failScan{store: store, t: t, timeout: opts.Timeout})
		default:
			return nil, fmt.Errorf("artifact registry scan machine: no step for the phase %s", t.Phase)
		}
	}
	m.acts = []reconcile.Action[artifactregistry.ScanState, artifactregistry.ScanDesiredState]{startScan{store: store, proxy: proxy}}
	return m, nil
}

// Type returns the artifact registry scan.
func (m *Machine) Type() entity.Type { return artifactregistry.ScanType() }

// Current reads the rows of the scans of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := scanIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps begin_scan, finish_scan and fail_scan.
func (m *Machine) Steps() []reconcile.Step[artifactregistry.ScanState, artifactregistry.ScanDesiredState] {
	return m.steps
}

// Actions returns the Action start_scan.
func (m *Machine) Actions() []reconcile.Action[artifactregistry.ScanState, artifactregistry.ScanDesiredState] {
	return m.acts
}

func scanIDs(ids []entity.RuntimeID) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ids))
	for _, r := range ids {
		if r.Type != artifactregistry.ScanType() {
			return nil, fmt.Errorf("artifact registry scan machine: %s is not a scan", r.Type)
		}
		out = append(out, r.UUID)
	}
	return out, nil
}

func rowIDs(rows []Row) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID.UUID)
	}
	return out
}

func runtimeIDs(ids []uuid.UUID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.RuntimeID{Type: artifactregistry.ScanType(), UUID: id})
	}
	return out
}

// results is Done for a row whose id is in done and Stale for any other.
func results(rows []Row, done []uuid.UUID, kind reconcile.ResultKind) []reconcile.Result {
	set := make(map[uuid.UUID]struct{}, len(done))
	for _, id := range done {
		set[id] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		k := reconcile.Stale
		if _, ok := set[r.ID.UUID]; ok {
			k = kind
		}
		out = append(out, reconcile.Result{Kind: k})
	}
	return out
}
