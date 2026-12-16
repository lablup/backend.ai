package workersession

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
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

// codeRuntimeUnavailable is the error code of a request the runtime did not take.
const codeRuntimeUnavailable = "runtime_unavailable"

// codeUnknownAgent is the error code of a kernel the runtime reports on an agent that does not exist.
const codeUnknownAgent = "unknown_agent"

// ActionCandidates returns at most a.Limit sessions in a.State that need the request of the
// Action a.Phase, leaving out a.Skip and the sessions within the backoff of a failure of the
// phase.
func (s *Store) ActionCandidates(ctx context.Context, a session.ActionScan) ([]entity.SessionID, error) {
	bs, ms := a.Base.Seconds(), a.Maximum.Seconds()
	sk := sessionUUIDs(a.Skip)
	var ids []entity.SessionID
	var err error
	switch {
	case a.Phase == session.PhasePrepareImages:
		ids, err = s.q.PrepareImagesCandidates(ctx, s.pool, sqlgen.PrepareImagesCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseCreateKernels:
		ids, err = s.q.CreateKernelsCandidates(ctx, s.pool, sqlgen.CreateKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseDeleteKernels && a.State == session.StateStopping:
		ids, err = s.q.DeleteStoppingKernelsCandidates(ctx, s.pool, sqlgen.DeleteStoppingKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseDeleteKernels && a.State == session.StateTerminating:
		ids, err = s.q.DeleteTerminatingKernelsCandidates(ctx, s.pool, sqlgen.DeleteTerminatingKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	default:
		return nil, fmt.Errorf("no action %s in %s", a.Phase, a.State)
	}
	if err != nil {
		return nil, fmt.Errorf("find the sessions for %s in %s: %w", a.Phase, a.State, err)
	}
	return ids, nil
}

// ImageRequests returns the image requests of the kernels of the sessions that wait for their
// image, and registers the runtime object of each kernel in the same transaction.
func (s *Store) ImageRequests(ctx context.Context, ids []entity.SessionID) ([]session.ImageRequest, error) {
	var out []session.ImageRequest
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := s.q.PreparingRequests(ctx, tx, sessionUUIDs(ids))
		if err != nil {
			return fmt.Errorf("read the kernels to prepare: %w", err)
		}
		kernels := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			kernels = append(kernels, r.ID)
			if r.AgentID == nil {
				continue
			}
			out = append(out, session.ImageRequest{
				Name: kernelName(r.ID), Kernel: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID,
				AgentID: *r.AgentID, Image: r.Image, Architecture: r.Architecture,
			})
		}
		if err := s.q.RegisterKernelObjects(ctx, tx, kernels); err != nil {
			return fmt.Errorf("register the runtime objects: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the image requests: %w", err)
	}
	return out, nil
}

// KernelRequests returns the creation requests of the kernels of the sessions that wait for
// their creation.
func (s *Store) KernelRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRequest, error) {
	rows, err := s.q.CreatingRequests(ctx, s.pool, sessionUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the kernels to create: %w", err)
	}
	kernels := make([]uuid.UUID, 0, len(rows))
	groups := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		kernels = append(kernels, r.ID)
		groups = append(groups, r.KernelGroupID)
	}
	slots, err := s.q.KernelSlots(ctx, s.pool, kernels)
	if err != nil {
		return nil, fmt.Errorf("read the resource slots: %w", err)
	}
	environ, err := s.q.KernelGroupEnviron(ctx, s.pool, groups)
	if err != nil {
		return nil, fmt.Errorf("read the environment: %w", err)
	}
	mounts, err := s.q.KernelGroupMounts(ctx, s.pool, groups)
	if err != nil {
		return nil, fmt.Errorf("read the mounts: %w", err)
	}
	slotsOf := map[uuid.UUID][]session.Slot{}
	for _, r := range slots {
		slotsOf[r.KernelID] = append(slotsOf[r.KernelID], session.Slot{SlotName: r.SlotName, Quantity: r.Quantity})
	}
	environOf := map[uuid.UUID]map[string]string{}
	for _, r := range environ {
		if environOf[r.KernelGroupID] == nil {
			environOf[r.KernelGroupID] = map[string]string{}
		}
		environOf[r.KernelGroupID][r.Key] = r.Value
	}
	mountsOf := map[uuid.UUID][]session.KernelMount{}
	for _, r := range mounts {
		mountsOf[r.KernelGroupID] = append(mountsOf[r.KernelGroupID], session.KernelMount{
			VFolderID: r.VfolderID, Subpath: r.Subpath, Destination: r.MountDestination, Permission: r.MountPerm,
		})
	}
	out := make([]session.KernelRequest, 0, len(rows))
	for _, r := range rows {
		if r.AgentID == nil {
			continue
		}
		req := session.KernelRequest{
			Name: kernelName(r.ID), Kernel: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID, SessionName: r.SessionName,
			AgentID: *r.AgentID, Image: r.Image, Architecture: r.Architecture,
			Resources: slotsOf[r.ID], Environ: maps.Clone(environOf[r.KernelGroupID]), Mounts: mountsOf[r.KernelGroupID],
			PreopenPorts: r.PreopenPorts, SupplementaryGID: r.SupplementaryGids,
			ClusterMode: session.ClusterMode(r.ClusterMode), ClusterSize: r.ClusterSize, ClusterRole: r.Role,
			ClusterIdx: r.ClusterIdx, LocalRank: r.LocalRank, ClusterHostname: r.ClusterHostname,
			NetworkID: r.NetworkID, UseSudo: r.UseSudo,
		}
		if r.Shmem.Valid {
			req.Shmem = &r.Shmem.Int64
		}
		if r.Uid.Valid {
			req.UID = &r.Uid.Int32
		}
		if r.MainGid.Valid {
			req.MainGID = &r.MainGid.Int32
		}
		if r.NetworkType.Valid {
			nt := session.NetworkType(r.NetworkType.String)
			req.NetworkType = &nt
		}
		if r.BootstrapScript.Valid {
			req.BootstrapScript = &r.BootstrapScript.String
		}
		if r.StartupCommand.Valid {
			req.StartupCommand = &r.StartupCommand.String
		}
		out = append(out, req)
	}
	return out, nil
}

// DeleteRequests returns the kernels of the sessions whose deletion the runtime has not
// reported.
func (s *Store) DeleteRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRef, error) {
	rows, err := s.q.DeletingKernels(ctx, s.pool, sessionUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the kernels to delete: %w", err)
	}
	out := make([]session.KernelRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, session.KernelRef{Kernel: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID})
	}
	return out, nil
}

// RecordAnswers records the answers of the runtime to the requests of phase for the sessions in
// state, in one transaction. A kernel the runtime gave up on is observed as failed. A session
// with a failed call gets a failure row of the phase. A session with none, whose last row of
// the phase was a failure, gets the completion row.
func (s *Store) RecordAnswers(ctx context.Context, a session.Answers) (session.ActionOutcome, error) {
	phase, state, ids, answers := a.Phase, a.State, a.IDs, a.List
	var out session.ActionOutcome
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		changes := history.Changes{}
		failed := map[entity.SessionID]bool{}
		rejected := map[entity.SessionID]bool{}
		for _, a := range answers {
			switch {
			case a.Err != "":
				failed[a.SessionID] = true
				changes.Failures = append(changes.Failures, history.Failure{
					Target: a.SessionID.Runtime(), State: sessionState(state), Phase: phase, ErrorCode: codeRuntimeUnavailable, Message: a.Err,
				})
			case a.Reply.Rejected:
				changed, err := s.recordFailed(ctx, tx, a)
				if err != nil {
					return err
				}
				if changed {
					rejected[a.SessionID] = true
				}
			}
		}
		var clean []uuid.UUID
		for _, id := range ids {
			if !failed[id] {
				clean = append(clean, id.UUID())
			}
		}
		last, err := s.q.LastRows(ctx, tx, sqlgen.LastRowsParams{TargetType: string(session.Type()), Ids: clean, Phase: phaseOf(phase)})
		if err != nil {
			return fmt.Errorf("read the last rows of the phase: %w", err)
		}
		for _, r := range last {
			if r.Result == string(history.ResultFailure) {
				changes.States = append(changes.States, history.StateChange{
					Target: entity.RuntimeID{Type: session.Type(), UUID: r.TargetID}, From: lifecycle.State(state), To: lifecycle.State(state),
					Result: history.ResultSuccess, Phase: phase,
				})
			}
		}
		if err := s.history.Record(ctx, tx, changes); err != nil {
			return err
		}
		out.Retry = slices.Collect(maps.Keys(failed))
		out.Applied = slices.Collect(maps.Keys(rejected))
		return nil
	})
	if err != nil {
		return session.ActionOutcome{}, fmt.Errorf("record the answers of %s: %w", phase, err)
	}
	return out, nil
}

// recordFailed observes the kernel of a rejected request as failed, with the reason.
func (s *Store) recordFailed(ctx context.Context, tx pgx.Tx, a session.Answer) (bool, error) {
	body, err := json.Marshal(session.KernelObserved{ErrorCode: a.Reply.Code, Message: a.Reply.Message})
	if err != nil {
		return false, fmt.Errorf("encode the reason: %w", err)
	}
	res, err := s.objects.Record(ctx, tx, runtimeobject.Report{
		Key:   runtimeobject.ObjectKey{Kind: session.KernelObjectKind, ID: kernelName(a.Kernel.UUID())},
		State: string(session.ObservedFailed), At: time.Now(), Observed: body,
	})
	if err != nil {
		return false, err
	}
	return res.Changed, nil
}

// ObserveCandidates returns at most o.Limit current kernels in o.State that have a runtime
// object and are not in o.Skip, leaving out the kernels within the backoff of a failure.
func (s *Store) ObserveCandidates(ctx context.Context, o session.ObserveScan) ([]entity.KernelID, error) {
	rows, err := s.q.ObserveCandidates(ctx, s.pool, sqlgen.ObserveCandidatesParams{
		FromState: string(o.State), Skip: kernelUUIDs(o.Skip), Phase: phaseOf(session.PhaseObserve),
		BaseSeconds: o.Base.Seconds(), MaxSeconds: o.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(o.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("find the kernels to observe in %s: %w", o.State, err)
	}
	return kernelIDs(rows), nil
}

// RecordObservations records what the runtime reports of kernels, and returns the kernels whose
// observed state changed.
func (s *Store) RecordObservations(ctx context.Context, reports []session.KernelReport) ([]entity.KernelID, error) {
	var changed []entity.KernelID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, r := range reports {
			obs := session.KernelObserved{ExitCode: r.ExitCode}
			if r.AgentID != nil {
				obs.AgentID = r.AgentID.UUID().String()
			}
			body, err := json.Marshal(obs)
			if err != nil {
				return fmt.Errorf("encode the observation: %w", err)
			}
			res, err := s.objects.Record(ctx, tx, runtimeobject.Report{
				Key: runtimeobject.ObjectKey{Kind: session.KernelObjectKind, ID: r.Name}, State: string(r.State), At: r.At, Observed: body,
			})
			if err != nil {
				return err
			}
			if res.Changed {
				changed = append(changed, entity.NewFieldID[entity.KernelKind](res.Target.UUID))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("record the observations: %w", err)
	}
	return changed, nil
}
