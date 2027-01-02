package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerproject "github.com/lablup/backend.ai/internal/store/worker/project"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	projectmachine "github.com/lablup/backend.ai/internal/worker/machines/project"
)

// projectSlot is the slot of the Machine of `projects`.
type projectSlot struct{}

func (projectSlot) table() string { return "projects" }

func (projectSlot) entityType() entity.Type { return entity.ProjectKind{}.Type() }

func (projectSlot) built() bool { return true }

func (projectSlot) register(w *reconcile.Worker, d machineDeps) error {
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		return err
	}
	projects, err := workerproject.New(workerproject.Deps{
		Pool: d.pool, Wake: d.wake, Deployments: deployments, Sessions: workersession.NewReplicaSessions()}, workerproject.Options{})
	if err != nil {
		return err
	}
	project, err := projectmachine.New(projects)
	if err != nil {
		return err
	}
	return reconcile.Register(w, project, d.opts)
}
