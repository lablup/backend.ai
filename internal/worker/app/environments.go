package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	workerexecutionenvironment "github.com/lablup/backend.ai/internal/store/worker/executionenvironment"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

const (
	defaultEnvironmentSyncInterval = 30 * time.Second
	defaultEnvironmentNodeInterval = 15 * time.Second
	defaultEnvironmentConcurrency  = 16
	environmentSetName             = "execution environments"
)

// EnvironmentsOptions configures the runtimes of the sessions and the networks (BEP-1099).
// Without it the worker has no runtime and the Machines of the sessions and networks run no
// Actions.
type EnvironmentsOptions struct {
	// Default is the Environment of a kernel on an agent no execution environment reported. It
	// is required.
	Default environment.Environment
	// Factories build the Environment of the registered environments, one for each kind.
	Factories []environment.Factory
	// AllowFake adds the factory of the fake kind (`environment.FakeFactory`), whose environments
	// keep their kernels in memory. Tests and local runs set it; a worker without it leaves an
	// environment of the fake kind out, with the error in its log.
	AllowFake bool
	// SyncInterval is the time between two reads of the registered environments. Zero means 30s.
	SyncInterval time.Duration
	// NodeInterval is the time between two node reports of an environment. Zero means 15s.
	NodeInterval time.Duration
	// Concurrency is the number of calls one environment takes at the same time. Zero means 16.
	Concurrency int
}

// environments is the completed form of EnvironmentsOptions.
type environments struct {
	registry  *environment.Registry
	sync      environment.SyncOptions
	node      environment.NodeOptions
	factories []environment.Factory
}

func (o *EnvironmentsOptions) complete() (*environments, error) {
	if o == nil {
		return nil, nil
	}
	if o.Default == nil {
		return nil, errors.New("environments: the default environment is required")
	}
	factories := o.Factories
	if o.AllowFake {
		factories = append(factories[:len(factories):len(factories)], environment.FakeFactory{})
	}
	opts := environment.Options{Concurrency: orDefault(o.Concurrency, defaultEnvironmentConcurrency)}
	reg, err := environment.NewRegistry(opts, o.Default, factories...)
	if err != nil {
		return nil, fmt.Errorf("environments: %w", err)
	}
	e := &environments{
		registry:  reg,
		factories: factories,
		sync:      environment.SyncOptions{Interval: orDefault(o.SyncInterval, defaultEnvironmentSyncInterval)},
		node:      environment.NodeOptions{Interval: orDefault(o.NodeInterval, defaultEnvironmentNodeInterval)},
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

// register adds the routine that keeps the registry up to date and the leased set that reports
// the nodes of each environment under its lease.
func (e *environments) register(w *reconcile.Worker, pool *pgxpool.Pool, secrets *secret.Pool) (*environment.Syncer, error) {
	source, err := workerexecutionenvironment.New(pool, secrets)
	if err != nil {
		return nil, err
	}
	agents, err := workeragent.New(pool)
	if err != nil {
		return nil, err
	}
	syncer, err := environment.NewSyncer(source, e.registry, reconcile.SystemClock{}, e.sync)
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
	return syncer, err
}
