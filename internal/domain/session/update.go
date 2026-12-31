package session

import (
	"fmt"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Limits of the values of a session.
const (
	MaxNameLength = 64
	MaxTagLength  = 64
	MinTier       = 0
	MaxTier       = 100
	// MaxBulkItems is the number of items a partial bulk operation takes at most.
	MaxBulkItems = 100
)

// UpdateInput is the input of an update. A field left out stays; a tag set to null is cleared.
type UpdateInput struct {
	Name *string
	Tag  patch.Value[string]
	Tier *int32
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.Name == nil && in.Tag.IsOmitted() && in.Tier == nil }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := checkName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if tag, ok := in.Tag.Get(); ok {
		if err := checkTag(errcode.Update, tag); err != nil {
			return err
		}
	}
	if in.Tier != nil && (*in.Tier < MinTier || *in.Tier > MaxTier) {
		return invalid(errcode.Update, fmt.Sprintf("tier %d is out of 0 to 100", *in.Tier))
	}
	return nil
}

// UpdateItem is one session of a partial bulk update.
type UpdateItem struct {
	ID    entity.SessionID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.SessionID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// CheckUpdatable rejects the update of a finished session, and a tier change of a session that
// is not pending.
func CheckUpdatable(cur Session, in UpdateInput) error {
	if cur.State.Finished() {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the session is finished")
	}
	if in.Tier != nil && cur.State != StatePending {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("only a pending session changes its tier")
	}
	return nil
}

// NameConflict is the conflict of a name an unfinished session of the user holds already.
func NameConflict(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the user has an unfinished session of this name")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each session once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.SessionID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no session is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d sessions are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.SessionID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("session %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// TerminateRequest is the request of a terminate.
type TerminateRequest struct {
	ID    entity.SessionID
	Force bool
}

// CheckAddressable checks that the address of an app of a session can be added, changed or moved.
// A stopped session takes it. A finished one released its addresses, one that is being terminated
// releases them, and the address of a replica is of its deployment.
func CheckAddressable(op errcode.Operation, cur Session) error {
	switch {
	case cur.ReplicaID != nil:
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg("the session is a replica of a deployment")
	case cur.State.Finished():
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the session has ended")
	case cur.DesiredState == DesiredTerminated || cur.State == StateTerminating:
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the session is being terminated")
	}
	return nil
}

// CheckTerminable reports whether the terminate request changes the session: false for a
// session that is finished, and for a session whose termination is requested already when the
// request is not a force. A request that changes nothing writes nothing and wakes nobody.
func CheckTerminable(cur Session, force bool) bool {
	if cur.State.Finished() {
		return false
	}
	return cur.DesiredState != DesiredTerminated || force
}

// CheckStop reports whether a stop request changes the session: it writes desired_state stopped
// on an interactive session that is not ending. A request for what is requested already writes
// nothing and wakes nobody.
func CheckStop(cur Session) (bool, error) {
	if err := checkDesiredChangeable(errcode.Update, cur); err != nil {
		return false, err
	}
	return cur.DesiredState != DesiredStopped, nil
}

// CheckStart reports whether a start request changes the session: it writes desired_state
// running on an interactive session that is stopping or stopped. A session whose desired state is
// running already writes nothing and wakes nobody.
func CheckStart(cur Session) (bool, error) {
	if err := checkDesiredChangeable(errcode.Update, cur); err != nil {
		return false, err
	}
	if cur.DesiredState == DesiredRunning {
		return false, nil
	}
	if cur.State != StateStopping && cur.State != StateStopped {
		return false, errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("only a stopping or stopped session starts")
	}
	return true, nil
}

// checkDesiredChangeable rejects what neither a stop nor a start accepts: a session that is not
// interactive, one that is terminating or finished, and one whose termination is requested.
func checkDesiredChangeable(op errcode.Operation, cur Session) error {
	switch {
	case cur.Kind != KindInteractive:
		return invalid(op, "only an interactive session stops and starts")
	case cur.State == StateTerminating || cur.State.Finished():
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the session is terminating or finished")
	case cur.DesiredState == DesiredTerminated:
		return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the termination of the session is requested")
	}
	return nil
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, out of 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkTag(op errcode.Operation, tag string) error {
	if n := utf8.RuneCountInString(tag); n > MaxTagLength {
		return invalid(op, fmt.Sprintf("tag has %d characters, over the limit %d", n, MaxTagLength))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
