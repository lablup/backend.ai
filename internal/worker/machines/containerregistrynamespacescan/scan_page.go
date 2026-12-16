package scanmachine

import (
	"context"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/reconcile"
)

const (
	scanPagePhase = "scan_page"
	// errorScanFailed is the code of a failed read that is tried again.
	errorScanFailed = "scan_failed"
)

// scanPage reads one page of a running scan and writes its images.
type scanPage struct {
	store    Store
	scanner  registryclient.Scanner
	deadline time.Duration
}

func (scanPage) Phase() string { return scanPagePhase }

func (scanPage) State() State { return registrynamespace.ScanRunning }

func (a scanPage) Candidates(ctx context.Context, b reconcile.Backoff, skip []entity.RuntimeID, limit int) ([]entity.RuntimeID, error) {
	skipped, err := scanIDs(skip)
	if err != nil {
		return nil, err
	}
	ids, err := a.store.ScanPageCandidates(ctx, registryclient.ScanPageQuery{
		Base: b.Base, Max: b.Max, Deadline: a.deadline, Skip: skipped, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	return runtimeIDs(ids), nil
}

// Apply reads a page for each row and writes it. It returns Applied for a scan whose last page
// is written or that the registry stops, Done for another page, Retry for a failed read and
// Stale for a scan that is no longer running.
func (a scanPage) Apply(ctx context.Context, rows []Row) ([]reconcile.Result, error) {
	ids, err := rowIDs(rows)
	if err != nil {
		return nil, err
	}
	targets, err := a.store.Targets(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[ID]registryclient.ScanTarget, len(targets))
	for _, t := range targets {
		byID[t.ID] = t
	}
	out := make([]reconcile.Result, len(rows))
	var failures []registryclient.ScanFailure
	for i, id := range ids {
		t, ok := byID[id]
		if !ok {
			out[i] = reconcile.Result{Kind: reconcile.Stale}
			continue
		}
		o, err := a.page(ctx, t)
		if err != nil {
			return nil, err
		}
		out[i] = reconcile.Result{Kind: o.kind}
		if o.failure != nil {
			failures = append(failures, *o.failure)
		}
	}
	if err := a.store.RecordFailures(ctx, failures); err != nil {
		return nil, err
	}
	return out, nil
}

// pageOutcome is the result of the read of one page and the failure row it needs.
type pageOutcome struct {
	kind    reconcile.ResultKind
	failure *registryclient.ScanFailure
}

// page reads and writes the page of one scan.
func (a scanPage) page(ctx context.Context, t registryclient.ScanTarget) (pageOutcome, error) {
	page, err := a.scanner.ScanPage(ctx, registryclient.ScanRequest{Target: t.Server, Reference: t.Reference, Cursor: t.Cursor})
	switch {
	case err != nil:
		return pageOutcome{kind: reconcile.Retry, failure: &registryclient.ScanFailure{ID: t.ID, Code: errorScanFailed, Message: err.Error()}}, nil
	case page.Stop != nil:
		return pageOutcome{kind: reconcile.Applied, failure: &registryclient.ScanFailure{ID: t.ID, Code: page.Stop.Code, Message: page.Stop.Message}}, nil
	}
	written, err := a.store.WritePage(ctx, registryclient.ScanPage{Target: t, Page: page})
	switch {
	case err != nil:
		return pageOutcome{}, err
	case !written:
		return pageOutcome{kind: reconcile.Stale}, nil
	case page.Next == "":
		return pageOutcome{kind: reconcile.Applied}, nil
	}
	return pageOutcome{kind: reconcile.Done}, nil
}
