package credentialmachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one credential.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store is the store of the credential Machine (`store/worker/credential`).
type Store interface {
	Current(ctx context.Context, ids []entity.CredentialID) ([]Row, error)
	BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.CredentialID, error)
	PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.CredentialID, error)
	BeginPurge(ctx context.Context, ids []entity.CredentialID) ([]entity.CredentialID, error)
	Purge(ctx context.Context, ids []entity.CredentialID) (credential.PurgeResult, error)
}

// Machine is the Machine of the credential. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("credential machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range lifecycle.ReadyPurgeTransitions() {
		switch t.Phase {
		case beginPurgePhase:
			m.steps = append(m.steps, beginPurge{store: store, t: t})
		case purgePhase:
			m.steps = append(m.steps, purge{store: store, t: t})
		default:
			return nil, fmt.Errorf("credential machine: no step for the phase %s", t.Phase)
		}
	}
	return m, nil
}

// Type returns the credential.
func (m *Machine) Type() entity.Type { return entity.CredentialKind{}.Type() }

// Current reads the rows of the credentials of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	ds, err := entityIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, ds)
}

// Steps returns the Steps of begin_purge and purge.
func (m *Machine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

func entityIDs(ids []entity.RuntimeID) ([]entity.CredentialID, error) {
	out := make([]entity.CredentialID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.CredentialKind](r)
		if err != nil {
			return nil, fmt.Errorf("credential machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.CredentialID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return entityIDs(ids)
}

func runtimeIDs(ids []entity.CredentialID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.CredentialID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}
