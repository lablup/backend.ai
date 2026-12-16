package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workercontainerregistrynamespace "github.com/lablup/backend.ai/internal/store/worker/containerregistrynamespace"
	containerregistrynamespacemachine "github.com/lablup/backend.ai/internal/worker/machines/containerregistrynamespace"
)

// containerRegistryNamespaceMachine is the slot of the Machine of `container_registry_namespaces`.
func containerRegistryNamespaceMachine() machineSlot { return containerRegistryNamespaceMachineSlot{} }

type containerRegistryNamespaceMachineSlot struct{}

func (containerRegistryNamespaceMachineSlot) table() string { return "container_registry_namespaces" }

func (containerRegistryNamespaceMachineSlot) entityType() entity.Type {
	return entity.ContainerRegistryNamespaceKind{}.Type()
}

func (containerRegistryNamespaceMachineSlot) built() bool { return true }

func (containerRegistryNamespaceMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	store, err := workercontainerregistrynamespace.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	m, err := containerregistrynamespacemachine.New(store)
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
