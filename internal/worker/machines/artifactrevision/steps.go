package artifactrevisionmachine

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// ruleStep is the Step of one Rule.
type ruleStep struct {
	store Store
	rule  artifactrevision.Rule
}

func (s ruleStep) Transition() worker.Transition[artifactrevision.State, artifactrevision.DesiredState] {
	return s.rule.Transition
}

func (s ruleStep) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.Candidates(ctx, s.rule, window(b, limit))
	return runtimeIDs(ids), err
}

func (s ruleStep) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	moved, err := s.store.Apply(ctx, s.rule, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

const (
	startImportPhase  = "start_import"
	cleanupFilesPhase = "cleanup_files"
)

func skipped(skip []entity.RuntimeID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(skip))
	for _, r := range skip {
		out = append(out, r.UUID)
	}
	return out
}

// startImport asks the Storage Proxy to pull the files of a pulling revision.
type startImport struct {
	store Store
	proxy Proxy
}

func (startImport) Phase() string { return startImportPhase }

func (startImport) State() artifactrevision.State { return artifactrevision.StatePulling }

func (a startImport) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.StartCandidates(ctx, artifactrevision.StartSpec{
		State: artifactrevision.StatePulling, Desired: artifactrevision.DesiredAvailable, Kind: artifactrevision.ImportObject, Phase: startImportPhase,
	}, skipped(skip), window(b, limit))
	return runtimeIDs(ids), err
}

// Apply returns Done for an import the Storage Proxy took, Retry for one it refused, with the
// failure row written, and Stale for a revision with no request.
func (a startImport) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	reqs, err := a.store.ImportRequests(ctx, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]artifactrevision.ImportRequest, len(reqs))
	for _, r := range reqs {
		byID[r.RevisionID] = r
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, row := range rows {
		req, ok := byID[row.ID.UUID]
		if !ok {
			out = append(out, reconcile.Result{Kind: reconcile.Stale})
			continue
		}
		out = append(out, a.start(ctx, row, req))
	}
	return out, nil
}

func (a startImport) start(ctx context.Context, row Row, req artifactrevision.ImportRequest) reconcile.Result {
	if err := a.proxy.StartImport(ctx, req); err != nil {
		if werr := a.store.RecordFailure(ctx, req.RevisionID, artifactrevision.Failure{State: row.State, Phase: startImportPhase, Message: err.Error()}); werr != nil {
			return reconcile.Result{Kind: reconcile.Stale}
		}
		return reconcile.Result{Kind: reconcile.Retry}
	}
	return reconcile.Result{Kind: reconcile.Done}
}

// cleanupFiles asks the Storage Proxy to stop the import of a cleaning revision and remove
// its files.
type cleanupFiles struct {
	store Store
	proxy Proxy
}

func (cleanupFiles) Phase() string { return cleanupFilesPhase }

func (cleanupFiles) State() artifactrevision.State { return artifactrevision.StateCleaning }

func (a cleanupFiles) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	ids, err := a.store.StartCandidates(ctx, artifactrevision.StartSpec{
		State: artifactrevision.StateCleaning, Desired: artifactrevision.DesiredScanned, Kind: artifactrevision.CleanupObject, Phase: cleanupFilesPhase,
	}, skipped(skip), window(b, limit))
	return runtimeIDs(ids), err
}

// Apply returns Done for a cleanup the Storage Proxy took, Retry for one it refused, with the
// failure row written, and Stale for a revision with no request.
func (a cleanupFiles) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	reqs, err := a.store.CleanupRequests(ctx, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]artifactrevision.CleanupRequest, len(reqs))
	for _, r := range reqs {
		byID[r.RevisionID] = r
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, row := range rows {
		req, ok := byID[row.ID.UUID]
		if !ok {
			out = append(out, reconcile.Result{Kind: reconcile.Stale})
			continue
		}
		out = append(out, a.clean(ctx, row, req))
	}
	return out, nil
}

func (a cleanupFiles) clean(ctx context.Context, row Row, req artifactrevision.CleanupRequest) reconcile.Result {
	if err := a.proxy.Cleanup(ctx, req); err != nil {
		if werr := a.store.RecordFailure(ctx, req.RevisionID, artifactrevision.Failure{State: row.State, Phase: cleanupFilesPhase, Message: err.Error()}); werr != nil {
			return reconcile.Result{Kind: reconcile.Stale}
		}
		return reconcile.Result{Kind: reconcile.Retry}
	}
	return reconcile.Result{Kind: reconcile.Done}
}

// window is the read of candidates under the backoff b.
func window(b reconcile.Backoff, limit int) artifactrevision.Window {
	return artifactrevision.Window{Base: b.Base, Maximum: b.Max, Limit: limit}
}
