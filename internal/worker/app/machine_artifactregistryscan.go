package app

import (
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerscan "github.com/lablup/backend.ai/internal/store/worker/artifactregistryscan"
	scanmachine "github.com/lablup/backend.ai/internal/worker/machines/artifactregistryscan"
)

// artifactRegistryScanMachine is the slot of the Machine of `artifact_registry_scans`. The
// worker has no Storage Proxy client yet, so it asks through scanmachine.Unavailable.
func artifactRegistryScanMachine() machineSlot { return scanMachineSlot{} }

type scanMachineSlot struct{}

func (scanMachineSlot) table() string { return "artifact_registry_scans" }

func (scanMachineSlot) entityType() entity.Type { return artifactregistry.ScanType() }

func (scanMachineSlot) built() bool { return true }

func (scanMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	scans, err := workerscan.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	m, err := scanmachine.New(scans, scanmachine.Unavailable{}, scanmachine.Options{})
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
