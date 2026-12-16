package app

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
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
	collab := workerdeployment.Collaborators{Sessions: unwiredSessions{}}
	if d.metricStore != nil {
		metrics, err := metricpresetservice.NewDeploymentMetrics(d.metricStore, metricpresetservice.Options{})
		if err != nil {
			return err
		}
		collab.Metrics = metrics
	}
	store, err := workerdeployment.New(d.pool, d.wake, collab)
	if err != nil {
		return err
	}
	deployments, err := deploymentmachine.New(store)
	if err != nil {
		return err
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		return err
	}
	replicas, err := replicamachine.New(store)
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

// unwiredSessions is the session creation and termination of the replicas until the worker has
// functions that run outside the API server: a call fails, and the failure is recorded for the
// backoff. The route collaborator is not set, so its Actions are not registered; the metric
// collaborator is set when the worker has a metric store address, and the auto scaling Actions
// are registered with it.
type unwiredSessions struct{}

func errSessionsUnwired() error {
	return errors.New("the worker has no session creation function for replicas")
}

func (unwiredSessions) Create(context.Context, pgx.Tx, deployment.ReplicaSession) (deployment.SessionResult, error) {
	return deployment.SessionResult{}, errSessionsUnwired()
}

func (unwiredSessions) Terminate(context.Context, pgx.Tx, []entity.SessionID, bool) error {
	return errSessionsUnwired()
}
