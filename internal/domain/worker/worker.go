// Package worker holds the types the worker shares between the reconcile layer and the
// stores: the lease, the wake-up notification, the failure and its record, and the row and
// the transition a state machine declares.
//
// It imports only entity and the standard library.
package worker

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Lease is the right of one holder to run the reconcilers of a lease name. Term grows
// each time a holder acquires the lease; Renew and Release are conditioned on it.
type Lease struct {
	Name   string
	Holder string
	Term   int64
}

// Notification wakes the loop. Connected is set each time the listener starts to listen,
// the first time included; then Type is empty and the loop checks every candidate, since a
// notification sent while it did not listen is lost.
type Notification struct {
	Type      entity.Type
	Connected bool
}

// Failure is the failure of one attempt that did not move the row, as a history row records
// it: State is both from_state and to_state (the state when the attempt was made), then
// phase, error_code and message.
type Failure struct {
	State   string
	Phase   string
	Code    string
	Message string
}

// FailureRecord is the failure of one target to record.
type FailureRecord struct {
	Target  entity.RuntimeID
	Failure Failure
}

// Row is the state and the desired state of one target. An empty Desired means no request
// to handle.
type Row[S, D ~string] struct {
	ID      entity.RuntimeID
	State   S
	Desired D
}

// Transition is one declared transition. It moves a row whose state is From and whose
// desired_state is Desired to To. When Removes is true it deletes the row instead, the
// to_state of its history row is Desired, and To is not used. When Ordered is true the
// targets of one scan are applied together in the order the scan found them, and the next
// scan runs after that; otherwise the loop splits them among its work routines, which apply
// them at the same time.
type Transition[S, D ~string] struct {
	Phase   string
	From    S
	Desired D
	To      S
	Removes bool
	Ordered bool
}
