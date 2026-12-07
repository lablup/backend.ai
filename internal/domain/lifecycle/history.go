package lifecycle

import (
	"time"

	"github.com/google/uuid"
)

// MaxHistoryLimit is the page limit of a history read.
const MaxHistoryLimit = 100

// HistoryEntry is a row of the transition history of an entity (BEP-1095): a request of
// the API, a step of the worker, or a health check.
type HistoryEntry struct {
	ID        uuid.UUID
	CreatedAt time.Time
	// Category is request, lifecycle or health.
	Category  string
	FromState *string
	ToState   string
	// ActorType is user or worker; ActorID is the user, and nil for the worker.
	ActorType *string
	ActorID   *uuid.UUID
	// Result is success or failure.
	Result    string
	ErrorCode *string
	Message   *string
	// Attempts counts the repeated failures the row merged.
	Attempts int
}
