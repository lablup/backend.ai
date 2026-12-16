package scanmachine

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const (
	beginScanPhase  = "begin_scan"
	finishScanPhase = "finish_scan"
	failScanPhase   = "fail_scan"
)

// beginScan moves a pending scan to running.
type beginScan struct{ store Store }

func (beginScan) Transition() worker.Transition[State, Desired] {
	return worker.Transition[State, Desired]{
		Phase: beginScanPhase, From: registrynamespace.ScanPending, Desired: registrynamespace.ScanDesiredSucceeded, To: registrynamespace.ScanRunning,
	}
}

func (s beginScan) Candidates(ctx context.Context, _ reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.BeginScanCandidates(ctx, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved scan and Stale for any other.
func (s beginScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.BeginScan(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// finishScan moves a running scan whose last page is read to succeeded.
type finishScan struct{ store Store }

func (finishScan) Transition() worker.Transition[State, Desired] {
	return worker.Transition[State, Desired]{
		Phase: finishScanPhase, From: registrynamespace.ScanRunning, Desired: registrynamespace.ScanDesiredSucceeded, To: registrynamespace.ScanSucceeded,
	}
}

func (s finishScan) Candidates(ctx context.Context, _ reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FinishScanCandidates(ctx, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved scan and Stale for any other.
func (s finishScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FinishScan(ctx, ids)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}

// failScan moves a running scan with pages left to failed.
type failScan struct {
	store    Store
	deadline time.Duration
}

func (failScan) Transition() worker.Transition[State, Desired] {
	return worker.Transition[State, Desired]{
		Phase: failScanPhase, From: registrynamespace.ScanRunning, Desired: registrynamespace.ScanDesiredSucceeded, To: registrynamespace.ScanFailed,
	}
}

func (s failScan) Candidates(ctx context.Context, _ reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.FailScanCandidates(ctx, s.deadline, limit)
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply returns Done for a moved scan and Stale for any other.
func (s failScan) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	moved, err := s.store.FailScan(ctx, ids, s.deadline)
	if err != nil {
		return nil, err
	}
	return results(rows, moved), nil
}
