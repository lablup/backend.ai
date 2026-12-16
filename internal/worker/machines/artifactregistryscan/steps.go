package artifactregistryscanmachine

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

type transition = worker.Transition[artifactregistry.ScanState, artifactregistry.ScanDesiredState]

// beginScan moves a pending scan to running.
type beginScan struct {
	store Store
	t     transition
}

func (s beginScan) Transition() transition { return s.t }

func (s beginScan) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.BeginCandidates(ctx, b.Base, b.Max, limit)
	return runtimeIDs(ids), err
}

func (s beginScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	moved, err := s.store.Begin(ctx, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	return results(rows, moved, reconcile.Done), nil
}

// finishScan settles a running scan whose observation is succeeded.
type finishScan struct {
	store Store
	t     transition
}

func (s finishScan) Transition() transition { return s.t }

func (s finishScan) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FinishCandidates(ctx, b.Base, b.Max, limit)
	return runtimeIDs(ids), err
}

func (s finishScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	done, err := s.store.Finish(ctx, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Done), nil
}

// failScan settles a running scan whose observation is failed, or that ran past the timeout.
type failScan struct {
	store   Store
	t       transition
	timeout time.Duration
}

func (s failScan) Transition() transition { return s.t }

func (s failScan) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FailCandidates(ctx, s.timeout, artifactregistry.Window{Base: b.Base, Maximum: b.Max, Limit: limit})
	return runtimeIDs(ids), err
}

func (s failScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	done, err := s.store.Fail(ctx, rowIDs(rows), s.timeout)
	if err != nil {
		return nil, err
	}
	return results(rows, done, reconcile.Done), nil
}

// startScan asks the Storage Proxy for a running scan that has no first report.
type startScan struct {
	store Store
	proxy Proxy
}

const startScanPhase = "start_scan"

func (startScan) Phase() string { return startScanPhase }

func (startScan) State() artifactregistry.ScanState { return artifactregistry.ScanRunning }

func (a startScan) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped := make([]uuid.UUID, 0, len(skip))
	for _, r := range skip {
		skipped = append(skipped, r.UUID)
	}
	ids, err := a.store.StartCandidates(ctx, skipped, artifactregistry.Window{Base: b.Base, Maximum: b.Max, Limit: limit})
	return runtimeIDs(ids), err
}

// Apply returns Done for a scan the Storage Proxy took, Retry for one it refused, with the
// failure row written, and Stale for a scan that is not running.
func (a startScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	reqs, err := a.store.Requests(ctx, rowIDs(rows))
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]artifactregistry.ScanRequest, len(reqs))
	for _, r := range reqs {
		byID[r.ScanID] = r
	}
	out := make([]reconcile.Result, 0, len(rows))
	for _, row := range rows {
		req, ok := byID[row.ID.UUID]
		if !ok {
			out = append(out, reconcile.Result{Kind: reconcile.Stale})
			continue
		}
		if err := a.proxy.StartScan(ctx, req); err != nil {
			if werr := a.store.RecordFailure(ctx, req.ScanID, artifactregistry.Failure{Phase: startScanPhase, Message: err.Error()}); werr != nil {
				return nil, werr
			}
			out = append(out, reconcile.Result{Kind: reconcile.Retry})
			continue
		}
		out = append(out, reconcile.Result{Kind: reconcile.Done})
	}
	return out, nil
}
