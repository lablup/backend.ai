package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerstorageproxy "github.com/lablup/backend.ai/internal/store/worker/storageproxy"
	workervfolder "github.com/lablup/backend.ai/internal/store/worker/vfolder"
	vfoldermachine "github.com/lablup/backend.ai/internal/worker/machines/vfolder"
	"github.com/lablup/backend.ai/internal/worker/storageproxyclient"
)

// vFolderMachine is the slot of the Machine of `vfolders` and of the Machine of its user directories
// (a field). Its Storage Proxy is the client of the configured Storage Proxies (newStorageProxy), or
// the fake one when none is configured.
func vFolderMachine() machineSlot { return vFolderMachineSlot{} }

type vFolderMachineSlot struct{}

func (vFolderMachineSlot) table() string { return "vfolders" }

func (vFolderMachineSlot) entityType() entity.Type { return entity.VFolderKind{}.Type() }

func (vFolderMachineSlot) built() bool { return true }

func (vFolderMachineSlot) fieldTypes() []entity.Type {
	return []entity.Type{entity.UserDirectoryKind{}.FieldType()}
}

func (vFolderMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	vfolders, err := workervfolder.New(d.pool)
	if err != nil {
		return err
	}
	proxy := d.storageProxy
	if proxy == nil {
		proxy = vfoldermachine.NewFake()
	}
	machine, err := vfoldermachine.New(vfolders, proxy)
	if err != nil {
		return err
	}
	if err := reconcile.Register(w, machine, d.opts); err != nil {
		return err
	}
	directories, err := vfoldermachine.NewUserDirectory(vfolders, proxy)
	if err != nil {
		return err
	}
	return reconcile.Register(w, directories, d.opts)
}

// newStorageProxy returns the client of the Storage Proxies of the config, which reads the worker
// keys and keeps the attempt state of its requests in the database, or nil when none is configured.
func newStorageProxy(pool *pgxpool.Pool, c Completed) (vfoldermachine.StorageProxy, error) {
	if len(c.storageProxies) == 0 {
		return nil, nil
	}
	keys, err := workerstorageproxy.New(pool, c.proxyKeys)
	if err != nil {
		return nil, err
	}
	opts := c.storageProxy
	opts.Attempts = keys
	return storageproxyclient.New(c.storageProxies, keys, opts)
}
