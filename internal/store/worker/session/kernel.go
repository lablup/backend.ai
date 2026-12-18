package workersession

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// observedOf is the observed state a transition of a kernel reads.
func observedOf(t session.KernelTransition) session.ObservedState {
	switch t.Phase {
	case session.PhasePrepared:
		return session.ObservedPrepared
	case session.PhaseKernelRun:
		return session.ObservedRunning
	default:
		return session.ObservedTerminated
	}
}

// KernelCandidates returns at most sc.Limit current kernels in the From of t whose runtime
// object reports what the transition reads, and whose last failure row of the phase is not
// within the backoff.
func (s *Store) KernelCandidates(ctx context.Context, t session.KernelTransition, sc session.Scan) ([]entity.KernelID, error) {
	bs, ms := sc.Base.Seconds(), sc.Maximum.Seconds()
	if t.Phase == session.PhaseKernelEnd {
		rows, err := s.q.EndedCandidates(ctx, s.pool, sqlgen.EndedCandidatesParams{
			FromState: string(t.From), Phase: phaseOf(t.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(sc.Limit),
		})
		if err != nil {
			return nil, fmt.Errorf("find the kernels to %s: %w", t.Phase, err)
		}
		return kernelIDs(rows), nil
	}
	rows, err := s.q.ObservedCandidates(ctx, s.pool, sqlgen.ObservedCandidatesParams{
		FromState: string(t.From), Observed: string(observedOf(t)), Phase: phaseOf(t.Phase),
		BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(sc.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the kernels to %s: %w", t.Phase, err)
	}
	return kernelIDs(rows), nil
}

// ApplyKernel applies t to the kernels of ids in one transaction: it locks the kernels in the
// From of t, keeps the ones whose runtime object still reports what the transition reads, and
// moves them with the allocations. It returns the kernels it moved.
func (s *Store) ApplyKernel(ctx context.Context, t session.KernelTransition, ids []entity.KernelID) (session.KernelOutcome, error) {
	var out session.KernelOutcome
	err := s.inTx(ctx, func(tx pgx.Tx) ([]entity.Type, error) {
		locked, err := s.q.LockKernels(ctx, tx, sqlgen.LockKernelsParams{Ids: kernelUUIDs(ids), FromState: string(t.From)})
		if err != nil {
			return nil, fmt.Errorf("lock the kernels: %w", err)
		}
		lockedIDs := make([]entity.KernelID, 0, len(locked))
		for _, r := range locked {
			lockedIDs = append(lockedIDs, entity.NewFieldID[entity.KernelKind](r.ID))
		}
		failed := false
		if t.Phase == session.PhaseKernelRun {
			var left []uuid.UUID
			left, failed, err = s.dropUnknownAgents(ctx, tx, kernelUUIDs(lockedIDs))
			if err != nil {
				return nil, err
			}
			lockedIDs = lockedIDs[:0:0]
			for _, id := range left {
				lockedIDs = append(lockedIDs, entity.NewFieldID[entity.KernelKind](id))
			}
		}
		moved, err := s.moveKernelsOf(ctx, tx, t, lockedIDs)
		if err != nil {
			return nil, err
		}
		out.Moved = moved
		changes := history.Changes{}
		for _, id := range moved {
			changes.States = append(changes.States, history.StateChange{
				Target: kernelTarget(id.UUID()), From: lifecycle.State(t.From), To: lifecycle.State(t.To),
			})
		}
		if err := s.history.Record(ctx, tx, changes); err != nil {
			return nil, err
		}
		if len(moved) == 0 && !failed {
			return nil, nil
		}
		return []entity.Type{sessionType()}, nil
	})
	if err != nil {
		return session.KernelOutcome{}, fmt.Errorf("apply %s of the kernels from %s: %w", t.Phase, t.From, err)
	}
	return out, nil
}

// moveKernelsOf moves the locked kernels that meet the condition of t.
func (s *Store) moveKernelsOf(ctx context.Context, tx pgx.Tx, t session.KernelTransition, ids []entity.KernelID) ([]entity.KernelID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uu := kernelUUIDs(ids)
	var met []uuid.UUID
	var err error
	if t.Phase == session.PhaseKernelEnd {
		met, err = s.q.UnobservedKernels(ctx, tx, uu)
	} else {
		met, err = s.q.ObservedKernels(ctx, tx, sqlgen.ObservedKernelsParams{Ids: uu, Observed: string(observedOf(t))})
	}
	if err != nil {
		return nil, fmt.Errorf("read the report of the kernels: %w", err)
	}
	if len(met) == 0 {
		return nil, nil
	}
	switch t.Phase {
	case session.PhaseKernelRun:
		if err := s.q.RunAllocations(ctx, tx, met); err != nil {
			return nil, fmt.Errorf("move the reserved quantity to used: %w", err)
		}
		rows, err := s.q.RunKernels(ctx, tx, met)
		if err != nil {
			return nil, fmt.Errorf("run the kernels: %w", err)
		}
		return runKernelIDs(rows), nil
	case session.PhaseSelfTerminate, session.PhaseKernelEnd:
		if err := s.q.FreeAllocations(ctx, tx, met); err != nil {
			return nil, fmt.Errorf("free the allocations: %w", err)
		}
		rows, err := s.q.EndKernels(ctx, tx, sqlgen.EndKernelsParams{Ids: met, FromState: string(t.From)})
		if err != nil {
			return nil, fmt.Errorf("end the kernels: %w", err)
		}
		out := make([]entity.KernelID, 0, len(rows))
		for _, r := range rows {
			out = append(out, entity.NewFieldID[entity.KernelKind](r.ID))
		}
		if t.Phase == session.PhaseKernelEnd {
			if err := s.markEnded(ctx, tx, out); err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		rows, err := s.q.MoveKernelsByID(ctx, tx, sqlgen.MoveKernelsByIDParams{ToState: string(t.To), Ids: met, FromState: string(t.From)})
		if err != nil {
			return nil, fmt.Errorf("move the kernels: %w", err)
		}
		out := make([]entity.KernelID, 0, len(rows))
		for _, r := range rows {
			out = append(out, entity.NewFieldID[entity.KernelKind](r.ID))
		}
		return out, nil
	}
}

func runKernelIDs(rows []sqlgen.RunKernelsRow) []entity.KernelID {
	out := make([]entity.KernelID, 0, len(rows))
	for _, r := range rows {
		out = append(out, entity.NewFieldID[entity.KernelKind](r.ID))
	}
	return out
}

// dropUnknownAgents turns the report of a kernel that runs on an agent that does not exist into
// a failed observation instead of a move that fails on the foreign key. It returns the other
// kernels and whether a failure was recorded; a kernel with a newer observation is skipped.
func (s *Store) dropUnknownAgents(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]uuid.UUID, bool, error) {
	unknown, err := s.q.UnknownAgentKernels(ctx, tx, ids)
	if err != nil {
		return nil, false, fmt.Errorf("find the kernels on an unknown agent: %w", err)
	}
	if len(unknown) == 0 {
		return ids, false, nil
	}
	body, err := json.Marshal(session.KernelObserved{ErrorCode: codeUnknownAgent, Message: "the runtime reports an agent that does not exist"})
	if err != nil {
		return nil, false, fmt.Errorf("encode the reason: %w", err)
	}
	recorded := false
	for _, id := range unknown {
		res, err := s.objects.Record(ctx, tx, runtimeobject.Report{
			Key:   runtimeobject.ObjectKey{Kind: session.KernelObjectKind, ID: kernelName(id)},
			State: string(session.ObservedFailed), At: time.Now(), Observed: body,
		})
		if err != nil {
			return nil, false, err
		}
		recorded = recorded || res.Applied
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return slices.Contains(unknown, id) }), recorded, nil
}

// markEnded marks the runtime objects of the kernels that ended by a termination request as
// released: they got TerminateKernel already, so the release does not ask again.
func (s *Store) markEnded(ctx context.Context, tx pgx.Tx, ids []entity.KernelID) error {
	for _, id := range ids {
		key := runtimeobject.ObjectKey{Kind: session.KernelObjectKind, ID: kernelName(id.UUID())}
		if _, err := s.objects.Merge(ctx, tx, key, []byte(`{"released": true}`)); err != nil {
			return fmt.Errorf("mark the kernel %s released: %w", key.ID, err)
		}
	}
	return nil
}
