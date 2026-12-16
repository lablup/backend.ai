package vfolder

import (
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// The phases of the worker Steps of a vfolder, and the Actions that start the storage work.
const (
	PhaseFinishCreate = "finish_create"
	PhaseFailCreate   = "fail_create"
	PhaseBeginPurge   = "begin_purge"
	PhasePurge        = "purge"
	PhaseCreateFolder = "create_folder"
	PhaseCloneFolder  = "clone_folder"
	PhaseDeleteFolder = "delete_folder"
)

// Transitions returns the transitions of a vfolder the worker applies. A creating vfolder
// goes to ready or to failed once its storage work reports. The purge request of the owner
// begins the purge from ready and from failed too, and the purge removes the row.
func Transitions() []worker.Transition[lifecycle.State, lifecycle.DesiredState] {
	return []worker.Transition[lifecycle.State, lifecycle.DesiredState]{
		{Phase: PhaseFinishCreate, From: StateCreating, Desired: lifecycle.NoRequest, To: lifecycle.StateReady},
		{Phase: PhaseFailCreate, From: StateCreating, Desired: lifecycle.NoRequest, To: StateFailed},
		{Phase: PhaseBeginPurge, From: lifecycle.StateDeleted, Desired: lifecycle.DesiredPurged, To: lifecycle.StatePurging},
		{Phase: PhaseBeginPurge, From: lifecycle.StateReady, Desired: lifecycle.DesiredPurged, To: lifecycle.StatePurging},
		{Phase: PhaseBeginPurge, From: StateFailed, Desired: lifecycle.DesiredPurged, To: lifecycle.StatePurging},
		{Phase: PhasePurge, From: lifecycle.StatePurging, Desired: lifecycle.DesiredPurged, Removes: true},
	}
}
