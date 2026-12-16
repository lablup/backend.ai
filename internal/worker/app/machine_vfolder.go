package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workervfolder "github.com/lablup/backend.ai/internal/store/worker/vfolder"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

// vFolderMachine is the slot of the Machine of `vfolders`. The Storage Proxy is the fake until
// the client of the Storage Proxy exists.
func vFolderMachine() machineSlot { return vFolderMachineSlot{} }

type vFolderMachineSlot struct{}

func (vFolderMachineSlot) table() string { return "vfolders" }

func (vFolderMachineSlot) entityType() entity.Type { return entity.VFolderKind{}.Type() }

func (vFolderMachineSlot) built() bool { return true }

func (vFolderMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	vfolders, err := workervfolder.New(d.pool)
	if err != nil {
		return err
	}
	machine, err := vfoldermachine.New(vfolders, vfoldermachine.NewFake())
	if err != nil {
		return err
	}
	return reconcile.Register(w, machine, d.opts)
}
