package deployment

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// ObservedGroup is a marked group whose environment is asked about its replicas.
type ObservedGroup struct {
	ID            ReplicaGroupID
	EnvironmentID entity.ExecutionEnvironmentID
	// At is the database time before the question; what was written later wins over the answer.
	At time.Time
	// AbsentWait is how long after an apply an absent group says nothing.
	AbsentWait   time.Duration
	DeploymentID entity.DeploymentID
	// EndedWindow is how old the end of a replica with no record may be for it to be recorded.
	EndedWindow time.Duration
	// Gone are the replicas missing from the reports long enough to end, with when each was
	// first seen missing.
	Gone map[string]time.Time
	// Lease is the lease the job observed under. The ready replicas of a report are written
	// only while it is held; a zero Lease is not read.
	Lease worker.Lease
}

// ObservationResult is what recording a report found.
type ObservationResult struct {
	// Missing are the replicas that have not ended and the report does not have.
	Missing []string
	// Problems are what of the report could not be recorded.
	Problems []ObservationProblem
}

// ObservationProblem is one replica whose report could not be fully recorded.
type ObservationProblem struct {
	Cause     ObservationCause
	Group     ReplicaGroupID
	RuntimeID string
	// Value is what was reported.
	Value string
}

// ObservationCause is why a report could not be fully recorded.
type ObservationCause string

// The causes of an ObservationProblem.
const (
	ObservationUnknownRevision ObservationCause = "revision_not_of_deployment"
	ObservationForeignAgent    ObservationCause = "agent_not_of_environment"
	ObservationUnknownDevice   ObservationCause = "unknown_device"
)
