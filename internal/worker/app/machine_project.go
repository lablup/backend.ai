package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
	projectmachine "github.com/lablup/backend.ai/internal/worker/machines/project"
)

// projectSlot is the slot of the Machine of `projects`.
type projectSlot struct{}

func (projectSlot) table() string { return "projects" }

func (projectSlot) entityType() entity.Type { return entity.ProjectKind{}.Type() }

func (projectSlot) built() bool { return true }

func (projectSlot) register(w *reconcile.Worker, d machineDeps) error {
	projects, err := workerproject.New(d.pool)
	if err != nil {
		return err
	}
	project, err := projectmachine.New(projects)
	if err != nil {
		return err
	}
	return reconcile.Register(w, project, d.opts)
}
