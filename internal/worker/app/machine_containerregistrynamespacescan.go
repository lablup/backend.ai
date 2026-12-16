package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespacescan"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespacescan"
)

// containerRegistryNamespaceScanMachine is the slot of the Machine of
// `container_registry_namespace_scans`. It reads the registries through
// registryclient.Unconfigured, so a scan stops until a client is wired.
func containerRegistryNamespaceScanMachine() machineSlot { return scanSlot{} }

// scanSlot is the slot of the Machine of `container_registry_namespace_scans`.
type scanSlot struct{}

func (scanSlot) table() string { return "container_registry_namespace_scans" }

func (scanSlot) entityType() entity.Type {
	return registrynamespace.ScanType()
}

func (scanSlot) built() bool { return true }

func (scanSlot) register(w *reconcile.Worker, d machineDeps) error {
	store, err := workerscan.New(d.pool)
	if err != nil {
		return err
	}
	scan, err := scanmachine.New(store, registryclient.Unconfigured{}, scanmachine.Options{})
	if err != nil {
		return err
	}
	return reconcile.Register(w, scan, d.opts)
}
