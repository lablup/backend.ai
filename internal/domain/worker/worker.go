// Package worker holds the types the worker shares between the reconcile layer and the
// stores: the lease, the wake-up notification, the failure and the retry record, and the
// purge state.
//
// It imports only entity, lifecycle and the standard library.
package worker

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Lease is the right of one holder to run the reconcilers of a lease name. Term grows
// each time another holder acquires the lease, and a write of the reconcile layer carries
// the Term it was made under.
type Lease struct {
	Name   string
	Holder string
	Term   int64
}

// Notification wakes the loop. When Reconnected is true the listener has connected again
// after a loss, Type is empty and the loop checks every candidate.
type Notification struct {
	Type        entity.Type
	Reconnected bool
}

// Failure is the failure a history row records: from_state equal to to_state, phase,
// error_code and message.
type Failure struct {
	State   string
	Phase   string
	Code    string
	Message string
}

// RetryRecord is the retry state of one target.
type RetryRecord struct {
	Target        entity.RuntimeID
	Failure       Failure
	NextAttemptAt time.Time
}

// PurgeState is the state and the desired state of the row a purge reads.
type PurgeState struct {
	State   lifecycle.State
	Desired lifecycle.DesiredState
}
