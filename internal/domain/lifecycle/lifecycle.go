package lifecycle

import (
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// DesiredState is the lifetime of an entity the API requested. The API writes it.
type DesiredState string

// The desired states.
const (
	DesiredReady   DesiredState = "ready"
	DesiredDeleted DesiredState = "deleted"
	DesiredPurged  DesiredState = "purged"
)

// Transition is a change of the lifetime a request asks for: the state it leads to and the
// permission operation the gate decides.
type Transition struct {
	Operation rbac.Operation
	To        DesiredState
}

// Lifecycle is the table of the transitions of one entity type: for each current state
// and each desired state, nil when the transition is allowed or the conflict error. A
// repeated request is allowed and changes nothing.
type Lifecycle struct {
	t     entity.Type
	cells map[DesiredState]map[DesiredState]error
}

// New returns the table of the entity type t.
func New(t entity.Type) Lifecycle {
	c := conflicts{t: t, name: strings.ReplaceAll(string(t), "_", " ")}
	return Lifecycle{t: t, cells: map[DesiredState]map[DesiredState]error{
		DesiredReady:   fromReady(c),
		DesiredDeleted: fromDeleted(),
		DesiredPurged:  fromPurged(c),
	}}
}

func fromReady(c conflicts) map[DesiredState]error {
	return map[DesiredState]error{
		DesiredReady:   nil,
		DesiredDeleted: nil,
		DesiredPurged:  c.purge("purge needs a soft deleted " + c.name + "; the " + c.name + " is ready"),
	}
}

func fromDeleted() map[DesiredState]error {
	return map[DesiredState]error{
		DesiredReady:   nil,
		DesiredDeleted: nil,
		DesiredPurged:  nil,
	}
}

func fromPurged(c conflicts) map[DesiredState]error {
	return map[DesiredState]error{
		DesiredReady:   c.restore("the " + c.name + " is purged and cannot be restored"),
		DesiredDeleted: c.softDelete("the " + c.name + " is purged"),
		DesiredPurged:  nil,
	}
}

// Move returns nil when an entity in the state cur may move to the state to, and the
// conflict of the table otherwise. A state the table does not know is an internal error.
func (l Lifecycle) Move(cur, to DesiredState) error {
	row, ok := l.cells[cur]
	if !ok {
		return l.unknown("unknown current state " + string(cur))
	}
	err, ok := row[to]
	if !ok {
		return l.unknown("unknown desired state " + string(to))
	}
	return err
}

func (l Lifecycle) unknown(msg string) error {
	return errcode.NewEntity(l.t, errcode.Update, errcode.Internal).WithMsg(msg)
}

// conflicts builds the conflict of a cell. The errcode operation is the one of the
// desired state the cell leads to.
type conflicts struct {
	t    entity.Type
	name string
}

func (c conflicts) restore(msg string) error {
	return errcode.NewEntity(c.t, errcode.Restore, errcode.Conflict).WithMsg(msg)
}

func (c conflicts) softDelete(msg string) error {
	return errcode.NewEntity(c.t, errcode.SoftDelete, errcode.Conflict).WithMsg(msg)
}

func (c conflicts) purge(msg string) error {
	return errcode.NewEntity(c.t, errcode.Purge, errcode.Conflict).WithMsg(msg)
}
