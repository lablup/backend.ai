package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Source lists the registered execution environments. The store implements it
// (`store/worker/executionenvironment`).
type Source interface {
	List(ctx context.Context) ([]executionenvironment.Registration, error)
}

// LeasePruner deletes the leases of the environments that no longer exist. The lease store
// implements it (`store/worker/lease`); it deletes only the expired lease of an environment whose
// row is gone.
type LeasePruner interface {
	DeleteRemovedEnvironmentLeases(ctx context.Context, prefix string) (int, error)
}

// SyncOptions tunes the Syncer.
type SyncOptions struct {
	// Interval is the time between two reads of the registered environments.
	Interval time.Duration
	// Leases deletes the lease rows of removed environments after each read. Nil keeps them.
	Leases LeasePruner
	// FirstRead is called once, after the first read that filled the registry, so that work
	// that left out everything before it does not wait for its poll. Nil calls nothing.
	FirstRead func()
}

// Validate checks the options.
func (o SyncOptions) Validate() error {
	if o.Interval <= 0 {
		return fmt.Errorf("environment sync interval must be positive: %s", o.Interval)
	}
	return nil
}

// Syncer keeps the Registry up to date with the registered environments. Every server runs it,
// whether or not it holds a lease: any server may run the Machines that call a runtime.
type Syncer struct {
	source Source
	reg    *Registry
	clock  reconcile.Clock
	opts   SyncOptions
}

// NewSyncer returns the Syncer.
func NewSyncer(source Source, reg *Registry, clock reconcile.Clock, opts SyncOptions) (*Syncer, error) {
	if source == nil || reg == nil || clock == nil {
		return nil, errors.New("environment syncer: source, registry and clock are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &Syncer{source: source, reg: reg, clock: clock, opts: opts}, nil
}

// Name names the routine.
func (s *Syncer) Name() string { return "environment sync" }

// Run reads the environments at once and every interval until ctx ends. A failed read or build
// is logged and tried again at the next interval. It returns nil.
func (s *Syncer) Run(ctx context.Context) error {
	for {
		if err := s.Sync(ctx); err != nil {
			slog.WarnContext(ctx, "sync the execution environments failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-s.clock.After(s.opts.Interval):
		}
	}
}

// Sync reads the registered environments once and updates the registry.
func (s *Syncer) Sync(ctx context.Context) error {
	regs, err := s.source.List(ctx)
	if err != nil {
		return err
	}
	first := !s.reg.Loaded()
	err = s.reg.Sync(ctx, regs)
	if first && s.opts.FirstRead != nil {
		s.opts.FirstRead()
	}
	if s.opts.Leases != nil {
		if _, pruneErr := s.opts.Leases.DeleteRemovedEnvironmentLeases(ctx, executionenvironment.LeasePrefix); pruneErr != nil {
			err = errors.Join(err, pruneErr)
		}
	}
	return err
}
