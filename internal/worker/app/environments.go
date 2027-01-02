package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	workerexecutionenvironment "github.com/lablup/backend.ai/internal/store/worker/executionenvironment"
	leasestore "github.com/lablup/backend.ai/internal/store/worker/lease"
	workerregistrycredential "github.com/lablup/backend.ai/internal/store/worker/registrycredential"
	"github.com/lablup/backend.ai/internal/worker/environment"
	"github.com/lablup/backend.ai/internal/worker/kubernetesenv"
)

const (
	defaultEnvironmentSyncInterval     = 30 * time.Second
	defaultEnvironmentNodeInterval     = 15 * time.Second
	defaultEnvironmentWatchInterval    = time.Second
	environmentWatchRetryMax           = time.Minute
	environmentWatchStopTimeout        = 5 * time.Second
	defaultEnvironmentNodeLabelTimeout = 5 * time.Second
	defaultEnvironmentConcurrency      = 16
	defaultUnsyncedWarnAfter           = 5 * time.Minute
	defaultEnvironmentConfirmTimeout   = 5 * time.Second
	environmentSetName                 = "execution environments"
)

// EnvironmentsOptions configures the runtimes of the sessions and the networks (BEP-1099).
// Without it the worker has no runtime and the Machines of the sessions and networks run no
// Actions.
type EnvironmentsOptions struct {
	// Default is the Environment of a kernel or a network no execution environment holds. It is
	// optional: without it such a kernel or network is left out of Observe and its Create and
	// Terminate fail with an error to retry, so a kernel is never read as gone. Only a worker that
	// must run kernels on agents of no environment (a fake one in a test) sets it.
	Default environment.Environment
	// Factories build the Environment of the registered environments, one for each kind, besides
	// the Kubernetes factory the worker builds on its stores (`worker/kubernetesenv`). A factory
	// of the kind kubernetes given here replaces it.
	Factories []environment.Factory
	// AllowFake adds the factory of the fake kind (`environment.FakeFactory`), whose environments
	// keep their kernels in memory. Tests and local runs set it; a worker without it leaves an
	// environment of the fake kind out, with the error in its log.
	AllowFake bool
	// SyncInterval is the time between two reads of the registered environments. Zero means 30s.
	SyncInterval time.Duration
	// NodeInterval is the time between two node reports of an environment. Zero means 15s.
	NodeInterval time.Duration
	// WatchInterval is the time between two matches of the running watches to the registered
	// environments. Zero means 1s.
	WatchInterval time.Duration
	// NodeLabelTimeout is the time one node report spends to label the nodes. Zero means 5s.
	NodeLabelTimeout time.Duration
	// Concurrency is the number of calls one environment takes at the same time. Zero means 16.
	Concurrency int
	// UnsyncedWarnAfter is how long an environment may stay unsynced before an Observe logs a
	// warning. Zero means 5m.
	UnsyncedWarnAfter time.Duration
	// ConfirmTimeout is how long the reads that confirm an absence may take. Zero means 5s.
	ConfirmTimeout time.Duration
}

// environments is the completed form of EnvironmentsOptions.
type environments struct {
	// registry is built by register, which has the stores the Kubernetes factory reads.
	registry    *environment.Registry
	def         environment.Environment
	concurrency int
	unsynced    time.Duration
	confirm     time.Duration
	sync        environment.SyncOptions
	node        environment.NodeOptions
	factories   []environment.Factory
	// watchInterval is EnvironmentsOptions.WatchInterval.
	watchInterval time.Duration
}

func (o *EnvironmentsOptions) complete() (*environments, error) {
	if o == nil {
		return nil, nil
	}
	factories := o.Factories
	if o.AllowFake {
		factories = append(factories[:len(factories):len(factories)], environment.FakeFactory{})
	}
	e := &environments{
		def:           o.Default,
		concurrency:   orDefault(o.Concurrency, defaultEnvironmentConcurrency),
		unsynced:      orDefault(o.UnsyncedWarnAfter, defaultUnsyncedWarnAfter),
		confirm:       orDefault(o.ConfirmTimeout, defaultEnvironmentConfirmTimeout),
		factories:     factories,
		watchInterval: orDefault(o.WatchInterval, defaultEnvironmentWatchInterval),
		sync:          environment.SyncOptions{Interval: orDefault(o.SyncInterval, defaultEnvironmentSyncInterval)},
		node: environment.NodeOptions{
			Interval:     orDefault(o.NodeInterval, defaultEnvironmentNodeInterval),
			LabelTimeout: orDefault(o.NodeLabelTimeout, defaultEnvironmentNodeLabelTimeout),
		},
	}
	if err := e.sync.Validate(); err != nil {
		return nil, err
	}
	return e, e.node.Validate()
}

func orDefault[T int | time.Duration](v, def T) T {
	if v == 0 {
		return def
	}
	return v
}

// register adds the leased set that reports the nodes of each environment under its lease, and
// returns the routines every server runs: the one that keeps the registry up to date and the
// watches of the environments.
func (e *environments) register(w *reconcile.Worker, pool *pgxpool.Pool, secrets *secret.Pool) ([]routine.Routine, error) {
	source, err := workerexecutionenvironment.New(pool, secrets)
	if err != nil {
		return nil, err
	}
	agents, err := workeragent.New(pool)
	if err != nil {
		return nil, err
	}
	registries, err := workerregistrycredential.New(pool, secrets)
	if err != nil {
		return nil, err
	}
	factories := e.factories
	if !slices.ContainsFunc(factories, func(f environment.Factory) bool { return f.Kind() == executionenvironment.KindKubernetes }) {
		factories = append(factories[:len(factories):len(factories)], kubernetesenv.Factory{Agents: agents, Registries: registries})
	}
	e.registry, err = environment.NewRegistry(environment.Options{Concurrency: e.concurrency, UnsyncedWarnAfter: e.unsynced, ConfirmTimeout: e.confirm}, e.def, factories...)
	if err != nil {
		return nil, fmt.Errorf("environments: %w", err)
	}
	leases, err := leasestore.New(pool)
	if err != nil {
		return nil, err
	}
	e.sync.Leases = leases
	e.sync.Capabilities = source
	syncer, err := environment.NewSyncer(source, e.registry, reconcile.SystemClock{}, e.sync)
	if err != nil {
		return nil, err
	}
	watches, err := environment.NewWatches(e.registry, changeSink{w: w}, reconcile.SystemClock{}, environment.WatchesOptions{
		Interval: e.watchInterval, RetryBase: e.watchInterval,
		RetryMax: max(environmentWatchRetryMax, e.watchInterval), StopTimeout: environmentWatchStopTimeout,
	})
	if err != nil {
		return nil, err
	}
	nodes, err := environment.NewNodeReport(e.registry, agents, reconcile.SystemClock{}, e.node)
	if err != nil {
		return nil, err
	}
	err = w.RegisterLeasedSet(reconcile.LeasedSet{
		Name: environmentSetName, Interval: e.sync.Interval, Names: nodes.LeaseNames, Job: nodes.Job,
	})
	return []routine.Routine{syncer, watches}, err
}

// changeSink asks the reconciler to check again what an environment says changed.
type changeSink struct{ w toucher }

// toucher is the part of reconcile.Worker changeSink calls.
type toucher interface {
	Touch(ids ...entity.RuntimeID)
	TouchType(t entity.Type)
}

func (s changeSink) Changed(c executionenvironment.Change) { s.w.Touch(c.Target) }

// Resynced checks every kernel and network again: a check made before the cache of the
// environment was filled got no answer. Those of the other environments are checked too, as
// the reconciler does not know the environment of a target.
func (s changeSink) Resynced(entity.ExecutionEnvironmentID) {
	s.w.TouchType(entity.KernelKind{}.FieldType())
	s.w.TouchType(network.Type())
}
