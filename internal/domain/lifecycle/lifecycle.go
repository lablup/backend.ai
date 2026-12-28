package lifecycle

import (
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// State is the current state of an entity in the deletion lifecycle. The API changes it
// between ready and deleted, and the worker moves it to purging.
type State string

// The states.
const (
	StateReady   State = "ready"
	StateDeleted State = "deleted"
	StatePurging State = "purging"
)

// DesiredState is the request the worker handles. NoRequest is the NULL of the column.
type DesiredState string

// The desired states.
const (
	NoRequest     DesiredState = ""
	DesiredPurged DesiredState = "purged"
)

// Transitions returns the transitions of the deletion lifecycle that the worker applies:
// the purge request of a deleted entity begins the purge, and the purge removes the row.
func Transitions() []worker.Transition[State, DesiredState] {
	return []worker.Transition[State, DesiredState]{
		{Phase: "begin_purge", From: StateDeleted, Desired: DesiredPurged, To: StatePurging},
		{Phase: "purge", From: StatePurging, Desired: DesiredPurged, Removes: true},
	}
}

// OwnedTransitions returns Transitions and the transition of an entity that has an owner: the
// purge of the owner writes desired_state purged to the child, and the child goes from ready
// to purging with no soft delete first. Its phase is begin_purge, as the transition from
// deleted, since the two have another From. The API accepts a purge request only on a deleted
// entity, so a ready row with desired_state purged is a child of a purged owner. An entity
// whose child can also be in another state (a vfolder in failed) adds the transition of that
// state.
func OwnedTransitions() []worker.Transition[State, DesiredState] {
	return append(
		[]worker.Transition[State, DesiredState]{
			{Phase: "begin_purge", From: StateReady, Desired: DesiredPurged, To: StatePurging},
		},
		Transitions()...,
	)
}

// ReadyPurgeTransitions returns the transitions of an entity that has no soft delete: the
// purge request on a ready row begins the purge and the purge removes the row. It has no
// transition from deleted. No standard function writes the purge request on a ready row yet:
// the store of such an entity writes desired_state itself.
func ReadyPurgeTransitions() []worker.Transition[State, DesiredState] {
	return []worker.Transition[State, DesiredState]{
		{Phase: "begin_purge", From: StateReady, Desired: DesiredPurged, To: StatePurging},
		Transitions()[1],
	}
}

// Conflicts builds the conflicts a request answers on an entity whose purge is requested
// or whose state does not accept it.
type Conflicts struct {
	t    entity.Type
	name string
}

// New returns the conflicts of the entity type t.
func New(t entity.Type) Conflicts {
	return Conflicts{t: t, name: strings.ReplaceAll(string(t), "_", " ")}
}

// Update is the conflict of an update of an entity that is deleted or purged.
func (c Conflicts) Update() error {
	return errcode.NewEntity(c.t, errcode.Update, errcode.Conflict).WithMsg("the " + c.name + " is deleted")
}

// SoftDelete is the conflict of a soft delete of an entity that is purged.
func (c Conflicts) SoftDelete() error {
	return errcode.NewEntity(c.t, errcode.SoftDelete, errcode.Conflict).WithMsg("the " + c.name + " is purged")
}

// Restore is the conflict of a restore of an entity that is purged.
func (c Conflicts) Restore() error {
	return errcode.NewEntity(c.t, errcode.Restore, errcode.Conflict).WithMsg("the " + c.name + " is purged and cannot be restored")
}

// Purge is the conflict of a purge request on an entity that is not soft deleted.
func (c Conflicts) Purge() error {
	return errcode.NewEntity(c.t, errcode.Purge, errcode.Conflict).WithMsg("purge needs a soft deleted " + c.name)
}
