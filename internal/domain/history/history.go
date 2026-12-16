package history

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Category tells which field of the target a record is about. FromState and ToState hold
// values of that field.
type Category string

// The categories.
const (
	// CategoryDesiredState is a change of the desired_state of the target (a request).
	CategoryDesiredState Category = "desired_state"
	// CategoryState is a change of the state of the target.
	CategoryState Category = "state"
	// CategoryObservedState is a change of a state observed from outside (runtime_observations).
	// It has no actor.
	CategoryObservedState Category = "observed_state"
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

// The actor types.
const (
	// ActorUser is a change made by a user; the record has the id of the user.
	ActorUser ActorType = "user"
	// ActorWorker is a change made by a worker; the record has no actor id.
	ActorWorker ActorType = "worker"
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
	// ActorType is who made the change. ActorID is the user and is nil for a worker.
	ActorType ActorType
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
