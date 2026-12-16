package artifactregistry

import "github.com/lablup/backend.ai/internal/domain/worker"

// The phases of the transitions the worker applies to a scan. The API writes create.
const (
	PhaseBeginScan  = "begin_scan"
	PhaseFinishScan = "finish_scan"
	PhaseFailScan   = "fail_scan"
)

// ScanTransitions returns the transitions the worker applies to a scan.
func ScanTransitions() []worker.Transition[ScanState, ScanDesiredState] {
	return []worker.Transition[ScanState, ScanDesiredState]{
		{Phase: PhaseBeginScan, From: ScanPending, Desired: ScanDesiredSucceeded, To: ScanRunning},
		{Phase: PhaseFinishScan, From: ScanRunning, Desired: ScanDesiredSucceeded, To: ScanSucceeded},
		{Phase: PhaseFailScan, From: ScanRunning, Desired: ScanDesiredSucceeded, To: ScanFailed},
	}
}
