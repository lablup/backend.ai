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

// ActorType is the kind of the actor of a change.
type ActorType string

// ActorUser is a change made by a user. A change by a worker has no actor.
const ActorUser ActorType = "user"

// Actor is who made a change.
type Actor struct {
	Type ActorType
	ID   uuid.UUID
}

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
	// Actor is the user that made the change; nil for a change by a worker and when no
	// actor is known.
	Actor     *Actor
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
