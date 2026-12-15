package usermachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one user.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store is the store of the user Machine (`store/worker/user`).
type Store interface {
	Current(ctx context.Context, ids []entity.UserID) ([]Row, error)
	BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error)
	BeginPurgeOwnedCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error)
	PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error)
	BeginPurge(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error)
	BeginPurgeOwned(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error)
	Purge(ctx context.Context, ids []entity.UserID) (user.PurgeResult, error)
	RequestChildrenCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.UserID, error)
	RequestChildren(ctx context.Context, ids []entity.UserID) ([]entity.UserID, error)
}

// Machine is the Machine of the user. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("user machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range lifecycle.OwnedTransitions() {
		switch {
		case t.Phase == beginPurgePhase && t.From == lifecycle.StateDeleted:
			m.steps = append(m.steps, beginPurge{store: store, t: t})
		case t.Phase == beginPurgePhase && t.From == lifecycle.StateReady:
			m.steps = append(m.steps, beginPurgeOwned{store: store, t: t})
		case t.Phase == purgePhase:
			m.steps = append(m.steps, purge{store: store, t: t})
		default:
			return nil, fmt.Errorf("user machine: no step for the phase %s from %s", t.Phase, t.From)
		}
	}
	return m, nil
}

// Type returns the user.
func (m *Machine) Type() entity.Type { return entity.UserKind{}.Type() }

// Current reads the rows of the users of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	list, err := userIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, list)
}

// Steps returns the Steps of begin_purge (from deleted and from ready) and purge.
func (m *Machine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

// Actions returns the Action request_children.
func (m *Machine) Actions() []reconcile.Action[lifecycle.State, lifecycle.DesiredState] {
	return []reconcile.Action[lifecycle.State, lifecycle.DesiredState]{requestChildren{store: m.store}}
}

func userIDs(ids []entity.RuntimeID) ([]entity.UserID, error) {
	out := make([]entity.UserID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.UserKind](r)
		if err != nil {
			return nil, fmt.Errorf("user machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.UserID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return userIDs(ids)
}

func runtimeIDs(ids []entity.UserID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.UserID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}

// results is the Done or Stale result of each row for the ids a move returned.
func results(rows []Row, moved []entity.UserID) []reconcile.Result {
	done := idSet(moved)
	out := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := done[r.ID]; ok {
			kind = reconcile.Done
		}
		out = append(out, reconcile.Result{Kind: kind})
	}
	return out
}
