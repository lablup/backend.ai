package artifactrevisionmachine

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the request of one revision.
type Row = worker.Row[artifactrevision.State, artifactrevision.DesiredState]

// Store is the store of the revision Machine (`store/worker/artifactrevision`).
type Store interface {
	Current(ctx context.Context, ids []uuid.UUID) ([]Row, error)
	Candidates(ctx context.Context, rule artifactrevision.Rule, w artifactrevision.Window) ([]uuid.UUID, error)
	StartCandidates(ctx context.Context, spec artifactrevision.StartSpec, skip []uuid.UUID, w artifactrevision.Window) ([]uuid.UUID, error)
	Apply(ctx context.Context, rule artifactrevision.Rule, ids []uuid.UUID) ([]uuid.UUID, error)
	ImportRequests(ctx context.Context, ids []uuid.UUID) ([]artifactrevision.ImportRequest, error)
	CleanupRequests(ctx context.Context, ids []uuid.UUID) ([]artifactrevision.CleanupRequest, error)
	RecordFailure(ctx context.Context, id uuid.UUID, f artifactrevision.Failure) error
}

// Proxy is the Storage Proxy as the revision Machine sees it. Asking twice with the same
// import id has no effect. The result of each operation comes back as the observation of its
// storage operation.
type Proxy interface {
	// StartImport asks the Storage Proxy to pull and verify the files of a revision.
	StartImport(ctx context.Context, req artifactrevision.ImportRequest) error
	// Cleanup asks the Storage Proxy to stop the import and, unless req.KeepFiles, remove the
	// files. A file that is gone is a success.
	Cleanup(ctx context.Context, req artifactrevision.CleanupRequest) error
}

// Options tunes the Machine.
type Options struct {
	// RequireApproval makes a verified import wait in needs_approval. The default is off: the
	// import ends in available.
	RequireApproval bool
}

// Machine is the Machine of the artifact revision. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[artifactrevision.State, artifactrevision.DesiredState]
	acts  []reconcile.Action[artifactrevision.State, artifactrevision.DesiredState]
}

// New returns the Machine on store and proxy.
func New(store Store, proxy Proxy, opts Options) (*Machine, error) {
	switch {
	case store == nil:
		return nil, errors.New("artifact revision machine: store is required")
	case proxy == nil:
		return nil, errors.New("artifact revision machine: proxy is required")
	}
	m := &Machine{store: store}
	for _, r := range artifactrevision.Rules(opts.RequireApproval) {
		m.steps = append(m.steps, ruleStep{store: store, rule: r})
	}
	m.acts = []reconcile.Action[artifactrevision.State, artifactrevision.DesiredState]{
		startImport{store: store, proxy: proxy},
		cleanupFiles{store: store, proxy: proxy},
	}
	return m, nil
}

// Type returns the artifact revision.
func (m *Machine) Type() entity.Type { return artifactrevision.Type() }

// Current reads the rows of the revisions of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := revisionIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Step of each Rule.
func (m *Machine) Steps() []reconcile.Step[artifactrevision.State, artifactrevision.DesiredState] {
	return m.steps
}

// Actions returns the Actions start_import and cleanup_files.
func (m *Machine) Actions() []reconcile.Action[artifactrevision.State, artifactrevision.DesiredState] {
	return m.acts
}

func revisionIDs(ids []entity.RuntimeID) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ids))
	for _, r := range ids {
		if r.Type != artifactrevision.Type() {
			return nil, fmt.Errorf("artifact revision machine: %s is not a revision", r.Type)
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
		out = append(out, entity.RuntimeID{Type: artifactrevision.Type(), UUID: id})
	}
	return out
}

// results is Done for a row whose id is in done and Stale for any other.
func results(rows []Row, done []uuid.UUID) []reconcile.Result {
	set := make(map[uuid.UUID]struct{}, len(done))
	for _, id := range done {
		set[id] = struct{}{}
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		k := reconcile.Stale
		if _, ok := set[r.ID.UUID]; ok {
			k = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: k})
	}
	return out
}
