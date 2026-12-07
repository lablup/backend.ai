package history

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Category tells which state of the target a record is about.
type Category string

// The categories.
const (
	// CategoryRequest is a change of desired_state.
	CategoryRequest Category = "request"
	// CategoryLifecycle is a change of state.
	CategoryLifecycle Category = "lifecycle"
	// CategoryHealth is a change of the health of the target.
	CategoryHealth Category = "health"
)

// Result is the outcome of the transition a record keeps.
type Result string

// The results.
const (
	ResultSuccess Result = "success"
	ResultFailure Result = "failure"
)

// Record is a row of transition_history as the layers exchange it. The target is named by
// its type and id: it has no foreign key, so the record stays when the target is purged.
type Record struct {
	ID         entity.TransitionHistoryID
	TargetType entity.Type
	TargetID   uuid.UUID
	Category   Category
	// FromState is nil for the creation of the first state.
	FromState *string
	ToState   string
	// ActorType is "user" or "worker"; nil when no actor is known.
	ActorType *string
	ActorID   *uuid.UUID
	Phase     *string
	Result    Result
	ErrorCode *string
	Message   *string
	// Attempts counts the merged repeated failures; it is at least 1.
	Attempts  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Item is a record with the cursor of its position in the order of the search.
type Item struct {
	Record Record
	Cursor string
}

// CursorPage is one page of a cursor search. There is no total count.
type CursorPage struct {
	Items []Item
	// HasNext tells that a record follows the page.
	HasNext bool
}
