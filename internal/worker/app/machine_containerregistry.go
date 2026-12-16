package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workercontainerregistry "github.com/lablup/backend.ai/internal/store/worker/containerregistry"
	containerregistrymachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistry"
)

// containerRegistryMachine is the slot of the Machine of `container_registries`.
func containerRegistryMachine() machineSlot { return containerRegistryMachineSlot{} }

type containerRegistryMachineSlot struct{}

func (containerRegistryMachineSlot) table() string { return "container_registries" }

func (containerRegistryMachineSlot) entityType() entity.Type {
	return entity.ContainerRegistryKind{}.Type()
}

func (containerRegistryMachineSlot) built() bool { return true }

func (containerRegistryMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	store, err := workercontainerregistry.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	m, err := containerregistrymachine.New(store)
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
