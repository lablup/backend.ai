package vfoldermachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one vfolder.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store is the store of the vfolder Machine (`store/worker/vfolder`).
type Store interface {
	Current(ctx context.Context, ids []entity.VFolderID) ([]Row, error)
	CreateFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	CloneFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	PurgeFolderCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	RunningCandidates(ctx context.Context, state lifecycle.State, limit int) ([]entity.VFolderID, error)
	FinishCreateCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	FailCreateCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	BeginPurgeCandidates(ctx context.Context, from lifecycle.State, b vfolder.Backoff, limit int) ([]entity.VFolderID, error)
	PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.VFolderID, error)
	Load(ctx context.Context, ids []entity.VFolderID) ([]vfolder.Work, error)
	Register(ctx context.Context, op vfolder.Operation, ids []entity.VFolderID) error
	Observe(ctx context.Context, op vfolder.Operation, statuses map[entity.VFolderID]vfolder.Status) error
	RecordFailures(ctx context.Context, state lifecycle.State, phase string, failures []vfolder.Failure) error
	FinishCreate(ctx context.Context, ids []entity.VFolderID) ([]entity.VFolderID, error)
	FailCreate(ctx context.Context, ids []entity.VFolderID) ([]entity.VFolderID, error)
	BeginPurge(ctx context.Context, from lifecycle.State, ids []entity.VFolderID) ([]entity.VFolderID, error)
	Purge(ctx context.Context, ids []entity.VFolderID) (vfolder.PurgeResult, error)
}

// StorageProxy is the Storage Proxy as the Machine uses it. A request is idempotent by its
// OperationID. An error is a request that did not reach the Storage Proxy or that it could not
// take, and is asked again after a backoff; a request it refuses for good is a Status in the
// state failed.
type StorageProxy interface {
	CreateFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error)
	CloneFolder(ctx context.Context, req vfolder.CloneRequest) (vfolder.Status, error)
	PurgeFolder(ctx context.Context, req vfolder.FolderRequest) (vfolder.Status, error)
	// CreateUserDirectory requests the directory of a user in a vfolder.
	CreateUserDirectory(ctx context.Context, req vfolder.UserDirectoryRequest) (vfolder.Status, error)
	// ListOperations returns a Listing for each operation of queries that has something to say: its
	// status, a Resend, or the Err of its own report. An operation the Storage Proxy has no report
	// of, and that is still to be waited for, is left out. A failure of one Storage Proxy or one
	// report is the Err of its operations, not of the call.
	ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error)
}

// pathRequirer is a StorageProxy that serves some volumes with a Storage Proxy: the folder of a
// vfolder on such a volume has a relative path once it is made.
type pathRequirer interface {
	Serves(volume string) bool
}

// The phases of the Actions that poll a running operation.
const (
	phasePollCreate = "poll_create"
	phasePollPurge  = "poll_purge"
)

// Machine is the Machine of the vfolder. Build it with New.
type Machine struct {
	store   Store
	proxy   StorageProxy
	steps   []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
	actions []reconcile.Action[lifecycle.State, lifecycle.DesiredState]
}

// New returns the Machine on store and proxy.
func New(store Store, proxy StorageProxy) (*Machine, error) {
	if store == nil {
		return nil, errors.New("vfolder machine: store is required")
	}
	if proxy == nil {
		return nil, errors.New("vfolder machine: proxy is required")
	}
	m := &Machine{store: store, proxy: proxy}
	paths, _ := proxy.(pathRequirer)
	for _, t := range vfolder.Transitions() {
		switch t.Phase {
		case vfolder.PhaseFinishCreate:
			m.steps = append(m.steps, finishCreate{store: store, t: t, paths: paths})
		case vfolder.PhaseFailCreate:
			m.steps = append(m.steps, failCreate{store: store, t: t})
		case vfolder.PhaseBeginPurge:
			m.steps = append(m.steps, beginPurge{store: store, t: t})
		case vfolder.PhasePurge:
			m.steps = append(m.steps, purge{store: store, t: t})
		default:
			return nil, fmt.Errorf("vfolder machine: no step for the phase %s from %s", t.Phase, t.From)
		}
	}
	m.actions = []reconcile.Action[lifecycle.State, lifecycle.DesiredState]{
		createFolder{store: store, proxy: proxy},
		cloneFolder{store: store, proxy: proxy},
		purgeFolder{store: store, proxy: proxy},
		poll{store: store, proxy: proxy, phase: phasePollCreate, state: vfolder.StateCreating, ops: []vfolder.Operation{vfolder.OperationCreateFolder, vfolder.OperationCloneFolder}},
		poll{store: store, proxy: proxy, phase: phasePollPurge, state: lifecycle.StatePurging, ops: []vfolder.Operation{vfolder.OperationPurgeFolder}},
	}
	return m, nil
}

// Type returns the vfolder.
func (m *Machine) Type() entity.Type { return vfolder.Type() }

// Current reads the rows of the vfolders of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := vfolderIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps finish_create, fail_create, begin_purge (from deleted, ready and
// failed) and purge.
func (m *Machine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Actions create_folder, clone_folder, purge_folder, poll_create and
// poll_purge.
func (m *Machine) Actions() []reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	return m.actions
}

func vfolderIDs(ids []entity.RuntimeID) ([]entity.VFolderID, error) {
	out := make([]entity.VFolderID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.VFolderKind](r)
		if err != nil {
			return nil, fmt.Errorf("vfolder machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.VFolderID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return vfolderIDs(ids)
}

func runtimeIDs(ids []entity.VFolderID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.VFolderID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}

// results is the Done or Stale result of each row for the ids a move returned.
func results(rows []Row, moved []entity.VFolderID) []reconcile.Result {
	done := idSet(moved)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := done[r.ID]; ok {
			kind = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out
}

// skipping returns the first limit of ids that are not in skip.
func skipping(ids []entity.VFolderID, skip []entity.RuntimeID, limit int) []entity.RuntimeID {
	skipped := make(map[entity.RuntimeID]struct{}, len(skip))
	for _, s := range skip {
		skipped[s] = struct{}{}
	}
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		if _, ok := skipped[id.Runtime()]; !ok && len(out) < limit {
			out = append(out, id.Runtime())
		}
	}
	return out
}
