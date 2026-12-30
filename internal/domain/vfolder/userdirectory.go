package vfolder

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// LocalName is the name of the vfolder of a project that holds the directory of each user.
const LocalName = ".local"

// UserDirectoryType is the field type of the directory of a user in a vfolder.
func UserDirectoryType() entity.Type { return entity.UserDirectoryKind{}.FieldType() }

// The phases of the transitions and the Actions of a user directory. The state of a user directory
// is creating (StateCreating), ready (lifecycle.StateReady) or failed (StateFailed), and it has no
// desired state.
const (
	PhaseFinishUserDirectory = "finish"
	PhaseFailUserDirectory   = "fail"
	PhaseCreateUserDirectory = "create_user_directory"
	PhasePollUserDirectory   = "poll_user_directory"
	// PhaseResetUserDirectory is the phase of the history row of a user directory set back to
	// creating: a failed one by a new session or replica, a ready one by the worker once a kernel
	// refused to start with it.
	PhaseResetUserDirectory = "reset"
)

// UserDirectoryTransitions returns the transitions of a user directory the worker applies: a
// creating directory goes to ready or to failed once the Storage Proxy reports. The transition
// `reset` (failed or ready to creating) is not one of them: it is recorded in the transaction of
// the session.
func UserDirectoryTransitions() []worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return []worker.Transition[lifecycle.State, lifecycle.DesiredState]{
		{Phase: PhaseFinishUserDirectory, From: StateCreating, Desired: lifecycle.NoRequest, To: lifecycle.StateReady},
		{Phase: PhaseFailUserDirectory, From: StateCreating, Desired: lifecycle.NoRequest, To: StateFailed},
	}
}

// UserDirectoryRequest is a request to make the directory of a user in the folder of a vfolder.
// UID is the owner of the directory, the uid of the kernels that mount it.
type UserDirectoryRequest struct {
	OperationID string
	Folder      Folder
	UserID      entity.UserID
	UID         uint32
}

// UserDirectoryWork is what the worker needs to request the creation of a user directory: the
// folder of its vfolder, its user and the uid of the kernels that mount it (session.KernelUID).
type UserDirectoryWork struct {
	ID     entity.UserDirectoryID
	UserID entity.UserID
	Folder Folder
	UID    uint32
}

// UserDirectoryFailure is the reason a worker request for a user directory did not work.
type UserDirectoryFailure struct {
	ID      entity.UserDirectoryID
	Code    string
	Message string
}

// UserDirectoryReport is a Status of the operation of the user directory in Work.
type UserDirectoryReport struct {
	Work   UserDirectoryWork
	Status Status
}

// OperationID returns the ID of the creation of the user directory of the work.
func (w UserDirectoryWork) OperationID() string {
	return UserDirectoryOperationID(w.Folder.VFolderID, w.UserID)
}

// Runtime returns the target of the runtime object of the operation: the user directory.
func (w UserDirectoryWork) Runtime() entity.RuntimeID {
	return entity.RuntimeID{Type: w.ID.FieldType(), UUID: w.ID.UUID()}
}
