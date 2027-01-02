package app

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	domainworker "github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
	workersession "github.com/lablup/backend.ai/internal/store/worker/session"
	"github.com/lablup/backend.ai/internal/worker/environment"
	deploymentmachine "github.com/lablup/backend.ai/internal/worker/machines/deployment"
	replicamachine "github.com/lablup/backend.ai/internal/worker/machines/replica"
	replicagroupmachine "github.com/lablup/backend.ai/internal/worker/machines/replicagroup"
	observedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/observedreplicagroup"
	releasedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedreplicagroup"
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
	sessions := workersession.NewReplicaSessions()
	collab := workerdeployment.Collaborators{Sessions: sessions}
	if d.environments != nil {
		contents, err := workersession.NewReplicaContents(sessions, d.secrets)
		if err != nil {
			return err
		}
		collab.Contents, collab.Environments = contents, d.environments
	}
	metrics, err := metricpresetservice.NewDeploymentMetrics(d.metricStore, metricpresetservice.Options{})
	if err != nil {
		return err
	}
	collab.Metrics = metrics
	store, err := workerdeployment.New(d.pool, d.wake, collab, workerdeployment.Options{
		ApplyBackoff: deployment.Backoff{Base: d.opts.Backoff.Base, Max: d.opts.Backoff.Max},
		// The limit runEnvironmentGroups gives the apply Action.
		ApplyCallTimeout: replicagroupmachine.DefaultCallTimeout,
	})
	if err != nil {
		return err
	}
	deployments, err := deploymentmachine.New(store, deploymentmachine.Options{AddressWriter: d.addresses})
	if err != nil {
		return err
	}
	groups, err := replicagroupmachine.New(store)
	if err != nil {
		return err
	}
	if err := runEnvironmentGroups(w, groups, environmentGroupDeps{store: store, runtimes: d.environments}); err != nil {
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

// environmentGroupDeps is what runs the replica groups on the environments that place their
// replicas; runtimes is nil for a worker with no execution environment.
type environmentGroupDeps struct {
	store    *workerdeployment.Store
	runtimes *environment.Registry
}

// runEnvironmentGroups adds the apply Actions to groups and registers the routines that delete
// the ended groups and record the replicas of the groups.
func runEnvironmentGroups(w *reconcile.Worker, groups *replicagroupmachine.Machine, d environmentGroupDeps) error {
	if d.runtimes == nil {
		return nil
	}
	router := environment.NewReplicaGroupRouter(d.runtimes)
	if err := groups.RunReplacements(d.store); err != nil {
		return err
	}
	// The deletion confirms a group once twice the time an apply may take has passed, so both take
	// the same limit.
	timeout := replicagroupmachine.DefaultCallTimeout
	if err := groups.RunEnvironments(d.store, router, replicagroupmachine.Options{CallTimeout: timeout}); err != nil {
		return err
	}
	job, err := releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
		Store: d.store, Groups: router, Runtimes: d.runtimes, Clock: reconcile.SystemClock{},
	}, releasedreplicagroupjob.Options{CallTimeout: timeout})
	if err != nil {
		return err
	}
	if err := w.RegisterRoutine(releasedreplicagroupjob.Name, job); err != nil {
		return err
	}
	observed, err := observedreplicagroupjob.New(observedreplicagroupjob.Deps{
		Store: d.store, Groups: router, Runtimes: d.runtimes, Clock: reconcile.SystemClock{},
	}, observedreplicagroupjob.Options{})
	if err != nil {
		return err
	}
	// A leased set of one name, as its job writes under the term of the lease.
	return w.RegisterLeasedSet(reconcile.LeasedSet{
		Name: "observed replica groups", Interval: observed.Interval(),
		Names: func(context.Context) ([]string, error) { return []string{observedreplicagroupjob.Name}, nil },
		Job:   func(l domainworker.Lease) routine.Routine { return observed.Under(l) },
	})
}
