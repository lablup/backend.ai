package domainmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one domain.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store is the store of the domain Machine (`store/worker/domain`).
type Store interface {
	Current(ctx context.Context, ids []entity.DomainID) ([]Row, error)
	BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error)
	PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error)
	BeginPurge(ctx context.Context, ids []entity.DomainID) ([]entity.DomainID, error)
	Purge(ctx context.Context, ids []entity.DomainID) (domain.PurgeResult, error)
	RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.DomainID, error)
	RequestChildren(ctx context.Context, ids []entity.DomainID) ([]entity.DomainID, error)
}

// Machine is the Machine of the domain. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("domain machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range lifecycle.Transitions() {
		switch t.Phase {
		case beginPurgePhase:
			m.steps = append(m.steps, beginPurge{store: store, t: t})
		case purgePhase:
			m.steps = append(m.steps, purge{store: store, t: t})
		default:
			return nil, fmt.Errorf("domain machine: no step for the phase %s", t.Phase)
		}
	}
	return m, nil
}

// Type returns the domain.
func (m *Machine) Type() entity.Type { return entity.DomainKind{}.Type() }

// Current reads the rows of the domains of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	ds, err := domainIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, ds)
}

// Steps returns the Steps of begin_purge and purge.
func (m *Machine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Action request_children.
func (m *Machine) Actions() []reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	return []reconcile.Action[lifecycle.State, lifecycle.DesiredState]{requestChildren{store: m.store}}
}

func domainIDs(ids []entity.RuntimeID) ([]entity.DomainID, error) {
	out := make([]entity.DomainID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.DomainKind](r)
		if err != nil {
			return nil, fmt.Errorf("domain machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.DomainID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return domainIDs(ids)
}

func runtimeIDs(ids []entity.DomainID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.DomainID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}
