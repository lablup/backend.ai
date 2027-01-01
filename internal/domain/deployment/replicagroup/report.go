package replicagroup

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
)

// ReplicaGroupReport is what an environment knows of a replica group.
type ReplicaGroupReport struct {
	Group  deploymententity.ReplicaGroupID
	Absent bool
	// Revision is the revision the environment confirmed the apply of.
	Revision deploymententity.RevisionID
	Scale    ScaleReport
	// Ready is the number of replicas of Revision that can take requests.
	Ready int32
	// Replicas includes the replicas of earlier revisions.
	Replicas []ReplicaReport
	Reason   string
}

// ScaleReport is the scale of a replica group.
type ScaleReport struct {
	// Auto is whether the environment writes the number now.
	Auto     bool
	Min, Max int32
	Replicas int32
}

// ReplicaReport is what an environment knows of a replica.
type ReplicaReport struct {
	// ID is the Pod UID for Kubernetes and the id of the slot for bare-metal.
	ID         string
	Revision   deploymententity.RevisionID
	State      ReplicaState
	Agent      entity.AgentID
	Reason     string
	Allocation *container.Allocation
	// StartedAt is used for the usage record.
	StartedAt *time.Time
	EndedAt   *time.Time
}

// ReplicaState is the state of a replica an environment reports.
type ReplicaState string

// The states of a replica an environment reports.
const (
	ReplicaPending ReplicaState = "pending"
	// ReplicaRunning is running and does not take requests yet.
	ReplicaRunning     ReplicaState = "running"
	ReplicaReady       ReplicaState = "ready"
	ReplicaTerminating ReplicaState = "terminating"
	ReplicaTerminated  ReplicaState = "terminated"
	// ReplicaLost is gone. The worker chooses a new slot.
	ReplicaLost ReplicaState = "lost"
	// ReplicaUnknown cannot be known because the connection to the node is lost.
	ReplicaUnknown ReplicaState = "unknown"
)
