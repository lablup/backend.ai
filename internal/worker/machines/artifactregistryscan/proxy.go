package artifactregistryscanmachine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
)

// Unavailable is the Proxy of a worker that has no Storage Proxy to ask. It refuses every
// scan, so the scan is retried and then fails on its timeout.
type Unavailable struct{}

// StartScan returns an error.
func (Unavailable) StartScan(context.Context, artifactregistry.ScanRequest) error {
	return errors.New("no storage proxy is configured")
}

// Reporter records the observation of the storage operation of a scan.
type Reporter interface {
	Report(ctx context.Context, id uuid.UUID, state string, observed []byte) error
}

// Fake is a Proxy that reports at once. It reports Result as succeeded, or Failure as failed
// when Failure is not empty. It is the Storage Proxy of tests and of a local stack.
type Fake struct {
	Reporter Reporter
	Result   artifactregistry.ScanReport
	Failure  string
}

// StartScan reports the result of the scan.
func (f Fake) StartScan(ctx context.Context, req artifactregistry.ScanRequest) error {
	state, report := artifactregistry.ObservedScanSucceeded, f.Result
	if f.Failure != "" {
		state, report = artifactregistry.ObservedScanFailed, artifactregistry.ScanReport{Error: f.Failure}
	}
	observed, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return f.Reporter.Report(ctx, req.ScanID, state, observed)
}
