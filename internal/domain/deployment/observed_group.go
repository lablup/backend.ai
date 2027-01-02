package deployment

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ObservedGroup is a marked group whose environment is asked about its replicas.
type ObservedGroup struct {
	ID            ReplicaGroupID
	EnvironmentID entity.ExecutionEnvironmentID
	// At is the database time before the question; what was written later wins over the answer.
	At time.Time
	// AbsentWait is how long after an apply an absent group says nothing.
	AbsentWait time.Duration
}
