package scanmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// DefaultDeadline is how long a scan may run, counted from the move to running.
const DefaultDeadline = time.Hour

// Row is the state and the desired state of one scan.
type Row = worker.Row[registrynamespace.ScanState, registrynamespace.ScanDesiredState]

// ID is the id of a scan.
type ID = entity.ContainerRegistryNamespaceScanID

// State and Desired are the types the Machine runs on.
type (
	State   = registrynamespace.ScanState
	Desired = registrynamespace.ScanDesiredState
)

// Store is the store of the scan Machine (`store/worker/containerregistrynamespacescan`).
type Store interface {
	Current(ctx context.Context, ids []ID) ([]Row, error)
	BeginScanCandidates(ctx context.Context, limit int) ([]ID, error)
	BeginScan(ctx context.Context, ids []ID) ([]ID, error)
	FinishScanCandidates(ctx context.Context, limit int) ([]ID, error)
	FinishScan(ctx context.Context, ids []ID) ([]ID, error)
	FailScanCandidates(ctx context.Context, deadline time.Duration, limit int) ([]ID, error)
	FailScan(ctx context.Context, ids []ID, deadline time.Duration) ([]ID, error)
	ScanPageCandidates(ctx context.Context, in registryclient.ScanPageQuery) ([]ID, error)
	Targets(ctx context.Context, ids []ID) ([]registryclient.ScanTarget, error)
	WritePage(ctx context.Context, in registryclient.ScanPage) (bool, error)
	RecordFailures(ctx context.Context, failures []registryclient.ScanFailure) error
}

// Options tune the Machine.
type Options struct {
	// Deadline is how long a scan may run, counted from the move to running. Zero is DefaultDeadline.
	Deadline time.Duration
}

// Machine is the Machine of the scan. Build it with New.
type Machine struct {
	store    Store
	scanner  registryclient.Scanner
	deadline time.Duration
}

// New returns the Machine on store, reading registries through scanner.
func New(store Store, scanner registryclient.Scanner, o Options) (*Machine, error) {
	switch {
	case store == nil:
		return nil, errors.New("container registry namespace scan machine: store is required")
	case scanner == nil:
		return nil, errors.New("container registry namespace scan machine: scanner is required")
	case o.Deadline < 0:
		return nil, fmt.Errorf("container registry namespace scan machine: deadline must not be negative: %s", o.Deadline)
	}
	if o.Deadline == 0 {
		o.Deadline = DefaultDeadline
	}
	return &Machine{store: store, scanner: scanner, deadline: o.Deadline}, nil
}

// Type returns the scan.
func (m *Machine) Type() entity.Type { return registrynamespace.ScanType() }

// Current reads the rows of the scans of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := scanIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps begin_scan, finish_scan and fail_scan, in that priority.
func (m *Machine) Steps() []reconcile.Step[State, Desired] {
	return []reconcile.Step[State, Desired]{
		beginScan{store: m.store},
		finishScan{store: m.store},
		failScan{store: m.store, deadline: m.deadline},
	}
}

// Actions returns the Action scan_page.
func (m *Machine) Actions() []reconcile.Action[State, Desired] {
	return []reconcile.Action[State, Desired]{scanPage{store: m.store, scanner: m.scanner, deadline: m.deadline}}
}

func scanIDs(ids []entity.RuntimeID) ([]ID, error) {
	out := make([]ID, 0, len(ids))
	for _, r := range ids {
		if r.Type != registrynamespace.ScanType() {
			return nil, fmt.Errorf("container registry namespace scan machine: %s is not a scan", r.Type)
		}
		out = append(out, entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](r.UUID))
	}
	return out, nil
}

func rowIDs(rows []Row) ([]ID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return scanIDs(ids)
}

func runtimeIDs(ids []ID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.RuntimeID{Type: registrynamespace.ScanType(), UUID: id.UUID()})
	}
	return out
}

func idSet(ids []ID) map[ID]struct{} {
	out := make(map[ID]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

// results is the Done or Stale result of each row for the ids a move returned.
func results(rows []Row, moved []ID) []reconcile.Result {
	done := idSet(moved)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := done[entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](r.ID.UUID)]; ok {
			kind = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out
}
