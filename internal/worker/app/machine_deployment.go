package app

import (
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
)

// deploymentSlot is the slot of the Machine of `deployments`. It registers the Machines of its
// fields too: the replica group and the replica, which have a state and no desired_state.
type deploymentSlot struct{}

func deploymentMachine() deploymentSlot { return deploymentSlot{} }

func (deploymentSlot) table() string { return "deployments" }

func (deploymentSlot) entityType() entity.Type { return deployment.Type() }

func (deploymentSlot) built() bool { return true }

func (deploymentSlot) fieldTypes() []entity.Type {
	return []entity.Type{deployment.ReplicaGroupKind{}.Type(), deployment.ReplicaKind{}.Type()}
}

func (deploymentSlot) register(w *reconcile.Worker, d machineDeps) error {
	// The metric collaborator is always set: with no default metric data source the auto scaling reads fail as
	// not configured.
	collab := workerdeployment.Collaborators{Sessions: workersession.NewReplicaSessions()}
	metrics, err := metricpresetservice.NewDeploymentMetrics(d.metricStore, metricpresetservice.Options{})
	if err != nil {
		return err
	}
	collab.Metrics = metrics
	store, err := workerdeployment.New(d.pool, d.wake, collab, workerdeployment.Options{})
	if err != nil {
		return err
	}
	deployments, err := deploymentmachine.New(store, deploymentmachine.Options{Addresses: d.addresses, WebUIOrigins: d.webUIOrigins})
	if err != nil {
		return err
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		return err
	}
	replicas, err := replicamachine.New(store, d.health, d.labels)
	if err != nil {
		return err
	}
	if err := reconcile.Register(w, deployments, d.opts); err != nil {
		return err
	}
	if err := reconcile.Register(w, groups, d.opts); err != nil {
		return err
	}
	return reconcile.Register(w, replicas, d.opts)
}
