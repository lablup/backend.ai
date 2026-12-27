package workersession

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// Candidates returns at most sc.Limit sessions in the From of t with its Desired that meet the
// condition of the transition and the conditions of no earlier transition of the same From and
// Desired, and whose last failure row of the phase, after the last state change, is not within
// the backoff of sc.Base, at most sc.Maximum.
func (s *Store) Candidates(ctx context.Context, t session.Transition, sc session.Scan) ([]entity.SessionID, error) {
	ids, err := s.candidates(ctx, t, sc)
	if err != nil {
		return nil, fmt.Errorf("find the sessions to %s from %s: %w", t.Phase, t.From, err)
	}
	return ids, nil
}

func (s *Store) candidates(ctx context.Context, t session.Transition, sc session.Scan) ([]entity.SessionID, error) {
	switch t.Phase {
	case session.PhaseForceTerminate:
		return s.q.ForceCandidates(ctx, s.pool, forceParams(t, sc))
	case session.PhaseSchedule:
		return s.scheduleCandidates(ctx, t, sc)
	case session.PhaseCreate:
		return s.allKernels(ctx, kernelsHold{t: t, state: session.KernelPrepared, withoutFailed: true, sc: sc})
	case session.PhaseRun:
		return s.allKernels(ctx, kernelsHold{t: t, state: session.KernelRunning, withoutFailed: true, sc: sc})
	case session.PhaseStopped, session.PhaseRestart, session.PhaseTerminate:
		return s.allKernels(ctx, kernelsHold{t: t, state: session.KernelTerminated, sc: sc})
	case session.PhaseKernelTerminated:
		return s.q.AnyKernelTerminatedCandidates(ctx, s.pool, anyTerminatedParams(t, sc))
	case session.PhaseFail:
		return s.q.AnyKernelFailedCandidates(ctx, s.pool, anyFailedParams(t, sc))
	case session.PhaseExpireBatch:
		return s.q.ExpiredBatchCandidates(ctx, s.pool, expiredBatchParams(t, sc))
	case session.PhaseExpireIdle:
		return s.q.IdleExpiredCandidates(ctx, s.pool, idleExpiredParams(t, sc))
	default:
		return s.q.RequestCandidates(ctx, s.pool, requestParams(t, sc))
	}
}

// kernelsHold is the scan of the sessions all of whose current kernels are in state.
type kernelsHold struct {
	t             session.Transition
	state         session.KernelState
	withoutFailed bool
	sc            session.Scan
}

// nextKernelState is the state the kernels of a session in from reach before the session advances;
// the wait timeout does not take a session whose kernels are all in it. It is empty, a state of no
// kernel, for a state the transition `fail` does not start from.
func nextKernelState(from session.State) session.KernelState {
	switch from {
	case session.StatePreparing:
		return session.KernelPrepared
	case session.StateCreating:
		return session.KernelRunning
	case session.StatePending, session.StateReserved, session.StateRunning, session.StateStopping,
		session.StateStopped, session.StateTerminating, session.StateTerminated, session.StateCancelled:
		return ""
	}
	return ""
}

func (s *Store) allKernels(ctx context.Context, k kernelsHold) ([]entity.SessionID, error) {
	return s.q.AllKernelsCandidates(ctx, s.pool, sqlgen.AllKernelsCandidatesParams{
		FromState: string(k.t.From), DesiredState: string(k.t.Desired), KernelState: string(k.state), WithoutFailed: k.withoutFailed,
		Phase: phaseOf(k.t.Phase), BaseSeconds: k.sc.Base.Seconds(), MaxSeconds: k.sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(k.sc.Limit),
	})
}

func phaseOf(p string) pgtype.Text { return pgtype.Text{String: p, Valid: true} }

// lim returns limit as the LIMIT argument, at most math.MaxInt32.
func lim(limit int) int32 { return int32(min(limit, math.MaxInt32)) }

func forceParams(t session.Transition, sc session.Scan) sqlgen.ForceCandidatesParams {
	return sqlgen.ForceCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}

// scheduleParams reads the first page.
func scheduleParams(t session.Transition, sc session.Scan) sqlgen.ScheduleCandidatesParams {
	return sqlgen.ScheduleCandidatesParams{
		Holding:   holdingStates(),
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}

func anyTerminatedParams(t session.Transition, sc session.Scan) sqlgen.AnyKernelTerminatedCandidatesParams {
	return sqlgen.AnyKernelTerminatedCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}

func anyFailedParams(t session.Transition, sc session.Scan) sqlgen.AnyKernelFailedCandidatesParams {
	return sqlgen.AnyKernelFailedCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
		WaitTimeoutSeconds: sc.WaitTimeout.Seconds(), NextKernelState: string(nextKernelState(t.From)),
	}
}

func expiredBatchParams(t session.Transition, sc session.Scan) sqlgen.ExpiredBatchCandidatesParams {
	return sqlgen.ExpiredBatchCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}

func idleExpiredParams(t session.Transition, sc session.Scan) sqlgen.IdleExpiredCandidatesParams {
	return sqlgen.IdleExpiredCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}

func requestParams(t session.Transition, sc session.Scan) sqlgen.RequestCandidatesParams {
	return sqlgen.RequestCandidatesParams{
		FromState: string(t.From), DesiredState: string(t.Desired), Phase: phaseOf(t.Phase),
		BaseSeconds: sc.Base.Seconds(), MaxSeconds: sc.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(sc.Limit),
	}
}
