package sessionmachine

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// KernelMachine is the Machine of the kernel. Build it with NewKernel.
type KernelMachine struct {
	store   Store
	actions []reconcile.Action[session.KernelState, session.KernelDesired]
	steps   []reconcile.Step[session.KernelState, session.KernelDesired]
}

// NewKernel returns the Machine of the kernel on store. actions are the Actions it runs, none
// without a runtime.
func NewKernel(store Store, actions ...reconcile.Action[session.KernelState, session.KernelDesired]) (*KernelMachine, error) {
	if store == nil {
		return nil, errors.New("kernel machine: store is required")
	}
	m := &KernelMachine{store: store, actions: actions}
	for _, t := range session.KernelTransitions() {
		m.steps = append(m.steps, kernelStep{store: store, t: t})
	}
	return m, nil
}

// Type returns the kernel, a field of the session.
func (m *KernelMachine) Type() entity.Type { return kernelType() }

func kernelType() entity.Type { return entity.KernelKind{}.FieldType() }

// Current reads the rows of the kernels of ids.
func (m *KernelMachine) Current(ctx context.Context, ids []entity.RuntimeID) ([]KernelRow, error) {
	list, err := kernelIDs(ids)
	if err != nil {
		return nil, err
	}
	return m.store.CurrentKernels(ctx, list)
}

// Steps returns the Steps of session.KernelTransitions.
func (m *KernelMachine) Steps() []reconcile.Step[session.KernelState, session.KernelDesired] {
	return m.steps
}

// Actions returns the Actions of the Machine.
func (m *KernelMachine) Actions() []reconcile.Action[session.KernelState, session.KernelDesired] {
	return m.actions
}

func kernelIDs(ids []entity.RuntimeID) ([]entity.KernelID, error) {
	out := make([]entity.KernelID, 0, len(ids))
	for _, r := range ids {
		if r.Type != kernelType() {
			return nil, fmt.Errorf("kernel machine: %w", &entity.KindMismatchError{Want: kernelType(), Got: r.Type})
		}
		out = append(out, entity.NewFieldID[entity.KernelKind](r.UUID))
	}
	return out, nil
}

func kernelRuntimeIDs(ids []entity.KernelID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(ids))
	for _, id := range ids {
		out = append(out, entity.RuntimeID{Type: kernelType(), UUID: id.UUID()})
	}
	return out
}

// kernelStep is one transition of a kernel that a report of the runtime causes.
type kernelStep struct {
	store Store
	t     session.KernelTransition
}

func (s kernelStep) Transition() session.KernelTransition { return s.t }

func (s kernelStep) Candidates(ctx context.Context, b reconcile.Backoff, limit int) ([]entity.RuntimeID, error) {
	ids, err := s.store.KernelCandidates(ctx, s.t, session.Scan{Base: b.Base, Maximum: b.Max, Limit: limit})
	if err != nil {
		return nil, err
	}
	return kernelRuntimeIDs(ids), nil
}

// Apply returns Done for a moved kernel and Stale for any other.
func (s kernelStep) Apply(ctx context.Context, rows []KernelRow) ([]reconcile.Result, error) {
	ids := make([]entity.RuntimeID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	list, err := kernelIDs(ids)
	if err != nil {
		return nil, err
	}
	out, err := s.store.ApplyKernel(ctx, s.t, list)
	if err != nil {
		return nil, err
	}
	moved := make(map[entity.RuntimeID]struct{}, len(out.Moved))
	for _, id := range out.Moved {
		moved[entity.RuntimeID{Type: kernelType(), UUID: id.UUID()}] = struct{}{}
	}
	res := make([]reconcile.Result, 0, len(rows))
	for _, r := range rows {
		kind := reconcile.Stale
		if _, ok := moved[r.ID]; ok {
			kind = reconcile.Done
		}
		res = append(res, reconcile.Result{Kind: kind})
	}
	return res, nil
}
