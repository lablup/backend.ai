package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerstorageproxy "github.com/lablup/backend.ai/internal/store/worker/storageproxy"
	workervfolder "github.com/lablup/backend.ai/internal/store/worker/vfolder"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
)

// vFolderMachine is the slot of the Machine of `vfolders`. A volume that a configured Storage
// Proxy serves goes to it; the other volumes keep the fake Storage Proxy.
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
	var proxy vfoldermachine.StorageProxy = vfoldermachine.NewFake()
	if len(d.storageProxies) > 0 {
		keys, err := workerstorageproxy.New(d.pool, d.proxyKeys)
		if err != nil {
			return err
		}
		served, err := vfoldermachine.NewProxy(d.storageProxies, keys, vfoldermachine.ProxyOptions{})
		if err != nil {
			return err
		}
		proxy = vfoldermachine.Mux{Proxy: served, Fallback: proxy}
	}
	machine, err := vfoldermachine.New(vfolders, proxy)
	if err != nil {
		return err
	}
	return reconcile.Register(w, machine, d.opts)
}
