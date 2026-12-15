package imagemachine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Row is the state and the purge request of one image.
type Row = worker.Row[lifecycle.State, lifecycle.DesiredState]

// Store is the store of the image Machine (`store/worker/image`).
type Store interface {
	Current(ctx context.Context, ids []entity.ImageID) ([]Row, error)
	BeginPurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ImageID, error)
	PurgeCandidates(ctx context.Context, base, maximum time.Duration, limit int) ([]entity.ImageID, error)
	BeginPurge(ctx context.Context, ids []entity.ImageID) ([]entity.ImageID, error)
	Purge(ctx context.Context, ids []entity.ImageID) (image.PurgeResult, error)
}

// Machine is the Machine of the image. Build it with New.
type Machine struct {
	store Store
	steps []reconcile.Step[lifecycle.State, lifecycle.DesiredState]
}

// New returns the Machine on store.
func New(store Store) (*Machine, error) {
	if store == nil {
		return nil, errors.New("image machine: store is required")
	}
	m := &Machine{store: store}
	for _, t := range lifecycle.Transitions() {
		switch t.Phase {
		case beginPurgePhase:
			m.steps = append(m.steps, beginPurge{store: store, t: t})
		case purgePhase:
			m.steps = append(m.steps, purge{store: store, t: t})
		default:
			return nil, fmt.Errorf("image machine: no step for the phase %s", t.Phase)
		}
	}
	return m, nil
}

// Type returns the image.
func (m *Machine) Type() entity.Type { return entity.ImageKind{}.Type() }

// Current reads the rows of the images of ids.
func (m *Machine) Current(ctx context.Context, ids []entity.RuntimeID) ([]Row, error) {
	ds, err := imageIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.Current(ctx, ds)
}

// Steps returns the Steps of begin_purge and purge.
func (m *Machine) Steps() []reconcile.Step[lifecycle.State, lifecycle.DesiredState] {
	return m.steps
}

func imageIDs(ids []entity.RuntimeID) ([]entity.ImageID, error) {
	out := make([]entity.ImageID, 0, len(ids))
	for _, r := range ids {
		id, err := entity.As[entity.ImageKind](r)
		if err != nil {
			return nil, fmt.Errorf("image machine: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

func rowIDs(rows []Row) ([]entity.ImageID, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return imageIDs(ids)
}

func runtimeIDs(ids []entity.ImageID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.Runtime())
	}
	return out
}

func idSet(ids []entity.ImageID) map[entity.RuntimeID]struct{} {
	out := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		out[id.Runtime()] = struct{}{}
	}
	return out
}
