package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workernetwork "github.com/lablup/backend.ai/internal/store/worker/network"
	networkmachine "github.com/lablup/backend.ai/internal/worker/machines/network"
)

// networkMachine is the slot of the Machine of `networks`. It has no Actions without a runtime
// (`machineDeps.networks`).
func networkMachine() machineSlot { return networkMachineSlot{} }

type networkMachineSlot struct{}

func (networkMachineSlot) table() string { return "networks" }

func (networkMachineSlot) entityType() entity.Type { return entity.NetworkKind{}.Type() }

func (networkMachineSlot) built() bool { return true }

func (networkMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	networks, err := workernetwork.New(d.pool)
	if err != nil {
		return err
	}
	m, err := networkmachine.New(networks, d.networks, networkmachine.Options{CreateTimeout: d.networkCreate})
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
