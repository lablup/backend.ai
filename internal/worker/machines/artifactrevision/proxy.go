package artifactrevisionmachine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
)

// Unavailable is the Proxy of a worker that has no Storage Proxy to ask. It refuses every
// request, so the Action is retried with its backoff.
type Unavailable struct{}

// StartImport returns an error.
func (Unavailable) StartImport(context.Context, artifactrevision.ImportRequest) error {
	return errors.New("no storage proxy is configured")
}

// Cleanup returns an error.
func (Unavailable) Cleanup(context.Context, artifactrevision.CleanupRequest) error {
	return errors.New("no storage proxy is configured")
}

// Reporter records the observation of the storage operation of an import.
type Reporter interface {
	Report(ctx context.Context, key artifactrevision.ObjectKey, state string, observed []byte) error
}

// Fake is a Proxy that reports at once: an import completes with Report, or fails with
// Failure when it is not empty, and a cleanup is cleaned. It is the Storage Proxy of tests
// and of a local stack.
type Fake struct {
	Reporter Reporter
	Report   artifactrevision.ImportReport
	Failure  string
}

// StartImport reports the completion or the failure of the import.
func (f Fake) StartImport(ctx context.Context, req artifactrevision.ImportRequest) error {
	state, report := artifactrevision.ObservedCompleted, f.Report
	if f.Failure != "" {
		state, report = artifactrevision.ObservedFailed, artifactrevision.ImportReport{Error: f.Failure}
	}
	observed, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return f.Reporter.Report(ctx, artifactrevision.ObjectKey{ImportID: req.ImportID, Kind: artifactrevision.ImportObject}, state, observed)
}

// Cleanup reports that the work stopped and the files are gone.
func (f Fake) Cleanup(ctx context.Context, req artifactrevision.CleanupRequest) error {
	return f.Reporter.Report(ctx, artifactrevision.ObjectKey{ImportID: req.ImportID, Kind: artifactrevision.CleanupObject}, artifactrevision.ObservedCleaned, []byte("{}"))
}
