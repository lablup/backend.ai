package app

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/reconcile"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workerdeploymentgroup "github.com/lablup/backend.ai/internal/store/worker/deploymentgroup"
	deploymentgroupmachine "github.com/lablup/backend.ai/internal/worker/machines/deploymentgroup"
)

// deploymentGroupSlot is the slot of the Machine of `deployment_groups`.
type deploymentGroupSlot struct{}

func (deploymentGroupSlot) table() string { return "deployment_groups" }

func (deploymentGroupSlot) entityType() entity.Type { return deploymentgroup.Kind{}.Type() }

func (deploymentGroupSlot) built() bool { return true }

func (deploymentGroupSlot) register(w *reconcile.Worker, d machineDeps) error {
	deployments, err := workerdeployment.NewComponentDeployments()
	if err != nil {
		return err
	}
	store, err := workerdeploymentgroup.New(workerdeploymentgroup.Deps{
		Pool: d.pool, Wake: d.wake, Secrets: d.secrets, Deployments: deployments})
	if err != nil {
		return err
	}
	m, err := deploymentgroupmachine.New(store)
	if err != nil {
		return err
	}
	return reconcile.Register(w, m, d.opts)
}
