package app

import (
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerrevision "github.com/lablup/backend.ai/internal/store/worker/artifactrevision"
	revisionmachine "github.com/lablup/backend.ai/internal/worker/machines/artifactrevision"
)

// artifactRevisionMachine is the slot of the Machine of `artifact_revisions`. The worker has
// no Storage Proxy client yet, so it asks through revisionmachine.Unavailable. A verified
// import ends in available: the approval is off.
func artifactRevisionMachine() machineSlot { return revisionMachineSlot{} }

type revisionMachineSlot struct{}

func (revisionMachineSlot) table() string { return "artifact_revisions" }

func (revisionMachineSlot) entityType() entity.Type { return artifactrevision.Type() }

func (revisionMachineSlot) built() bool { return true }

func (revisionMachineSlot) register(w *reconcile.Worker, d machineDeps) error {
	revisions, err := workerrevision.New(d.pool)
	if err != nil {
		return err
	}
	m, err := revisionmachine.New(revisions, revisionmachine.Unavailable{}, revisionmachine.Options{})
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
