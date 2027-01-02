package workersession

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// The error code of a transition that moved with a failure result.
const (
	codeBatchTimeout   = "batch_timeout"
	codeRuntime        = "runtime_failed"
	codePrepareTimeout = "prepare_timeout"
	codeStartTimeout   = "start_timeout"
	// codeUserDirectory is the error code of a session that fails because the user directory of its
	// user failed and the report carried no code.
	codeUserDirectory = "user_directory_failed"
	// codeNetworkFailed is the error code of a session that fails because the network it owns
	// failed.
	codeNetworkFailed = "network_failed"
	// waitUserDirectory is the wait reason of a session that waits for the user directory of its
	// user, which the history row of a start timeout names.
	waitUserDirectory = "waiting_for_user_directory"
)

// Apply applies t to the sessions of ids in one transaction: it locks the rows in the From of t
// with its Desired, reads the condition of the transition, moves the sessions, their kernels,
// the allocations and the agents, and writes the history rows of the moves. A session that is
// not in the From of t, or does not meet its condition, is neither moved nor waiting.
// waitTimeout is the time a session may stay in preparing or creating before `fail` moves it;
// zero turns it off. The timeout does not move a session whose current kernels are all in the
// next state.
func (s *Store) Apply(ctx context.Context, t session.Transition, ids []entity.SessionID, waitTimeout time.Duration) (session.Outcome, error) {
	var out session.Outcome
	var omitted []omittedAddress
	err := s.inTx(ctx, func(tx pgx.Tx) ([]entity.Type, error) {
		a := &applying{s: s, tx: tx, t: t, waitTimeout: waitTimeout}
		var err error
		out, err = a.run(ctx, ids)
		if err != nil {
			return nil, err
		}
		if err := s.history.Record(ctx, tx, a.changes); err != nil {
			return nil, err
		}
		omitted = a.omitted
		if len(out.Moved) == 0 {
			return nil, nil
		}
		wakes := []entity.Type{}
		if a.directories {
			wakes = append(wakes, vfolder.UserDirectoryType())
		}
		if a.kernels {
			wakes = append(wakes, kernelType())
		}
		if a.networks {
			wakes = append(wakes, network.Type())
		}
		return wakes, nil
	})
	if err != nil {
		return session.Outcome{}, fmt.Errorf("apply %s of the sessions from %s: %w", t.Phase, t.From, err)
	}
	for _, o := range omitted {
		slog.WarnContext(ctx, "a component gets no address of a dependency, as the ingress of its token has none",
			"dependency_id", o.dependency, "ingress_id", o.ingress)
	}
	return out, nil
}

// applying is one Apply: its transaction and the history rows it collects.
type applying struct {
	s  *Store
	tx pgx.Tx
	t  session.Transition
	// waitTimeout is the wait timeout of the transition `fail`. Zero turns it off.
	waitTimeout time.Duration
	changes     history.Changes
	// kernels is true when a kernel changed state, so the Machine of the kernel is woken.
	kernels bool
	// networks is true when the purge of a network was requested, so the Machine of the network
	// is woken.
	networks bool
	// directories is true when a user directory is to be made again, so the Machine of the user
	// directory is woken.
	directories bool
	// omitted are the dependencies the kernels that moved to creating get no address of.
	omitted []omittedAddress
	// reasons are the failure reasons of the sessions that moved with a failure result.
	reasons map[entity.SessionID]reason
}

// reason is the error code and the message of a transition that moved with a failure result.
type reason struct {
	code    string
	message string
}

func (a *applying) run(ctx context.Context, ids []entity.SessionID) (session.Outcome, error) {
	if a.t.Phase == session.PhaseSchedule {
		if err := a.s.q.LockScheduler(ctx, a.tx, scheduleLockName); err != nil {
			return session.Outcome{}, fmt.Errorf("lock the scheduler: %w", err)
		}
	}
	locked, err := a.s.q.LockSessions(ctx, a.tx, sqlgen.LockSessionsParams{
		Ids: sessionUUIDs(ids), FromState: string(a.t.From), DesiredState: string(a.t.Desired),
		Forced: a.t.Phase == session.PhaseForceTerminate,
	})
	if err != nil {
		return session.Outcome{}, fmt.Errorf("lock the sessions: %w", err)
	}
	ok, err := a.satisfied(ctx, locked)
	if err != nil {
		return session.Outcome{}, err
	}
	if len(ok) == 0 {
		return session.Outcome{}, nil
	}
	if a.t.Phase == session.PhaseSchedule {
		return a.schedule(ctx, ok)
	}
	moved, err := a.move(ctx, ok)
	if err != nil {
		return session.Outcome{}, err
	}
	return session.Outcome{Moved: moved}, nil
}

// satisfied returns the locked sessions that meet the condition of the transition, which reads
// the dependencies, the kernels, the observations and the idle checks, in statements after the
// lock.
func (a *applying) satisfied(ctx context.Context, locked []sqlgen.LockSessionsRow) ([]sqlgen.LockSessionsRow, error) {
	ids := make([]uuid.UUID, 0, len(locked))
	for _, r := range locked {
		ids = append(ids, r.ID.UUID())
	}
	var met []entity.SessionID
	var err error
	switch a.t.Phase {
	case session.PhaseSchedule:
		met, err = a.s.q.DependenciesSucceeded(ctx, a.tx, ids)
	case session.PhaseCreate:
		met, err = a.s.q.AllKernelsHold(ctx, a.tx, sqlgen.AllKernelsHoldParams{Ids: ids, KernelState: string(session.KernelPrepared), WithoutFailed: true})
	case session.PhaseRun:
		met, err = a.s.q.AllKernelsHold(ctx, a.tx, sqlgen.AllKernelsHoldParams{Ids: ids, KernelState: string(session.KernelRunning), WithoutFailed: true})
	case session.PhaseStopped, session.PhaseRestart, session.PhaseTerminate:
		met, err = a.s.q.AllKernelsHold(ctx, a.tx, sqlgen.AllKernelsHoldParams{Ids: ids, KernelState: string(session.KernelTerminated)})
	case session.PhaseKernelTerminated:
		met, err = a.s.q.AnyKernelTerminated(ctx, a.tx, ids)
	case session.PhaseFail:
		met, err = a.s.q.AnyKernelFailed(ctx, a.tx, sqlgen.AnyKernelFailedParams{
			Ids: ids, WaitTimeoutSeconds: a.waitTimeout.Seconds(), NextKernelState: string(nextKernelState(a.t.From)),
		})
	case session.PhaseExpireBatch:
		met, err = a.s.q.ExpiredBatch(ctx, a.tx, ids)
	case session.PhaseExpireIdle:
		met, err = a.s.q.IdleExpired(ctx, a.tx, ids)
	default:
		return locked, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the condition of %s: %w", a.t.Phase, err)
	}
	in := make(map[entity.SessionID]struct{}, len(met))
	for _, id := range met {
		in[id] = struct{}{}
	}
	out := make([]sqlgen.LockSessionsRow, 0, len(met))
	for _, r := range locked {
		if _, ok := in[r.ID]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// holdingKernels are the states of a kernel that has no end yet and no termination begun.
func holdingKernels() []string {
	return []string{
		string(session.KernelPending), string(session.KernelPreparing), string(session.KernelPrepared),
		string(session.KernelCreating), string(session.KernelRunning),
	}
}

// move changes the kernels of the sessions as the phase asks, then the sessions.
func (a *applying) move(ctx context.Context, rows []sqlgen.LockSessionsRow) ([]entity.SessionID, error) {
	ids := make([]entity.SessionID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if err := a.kernelEffect(ctx, ids); err != nil {
		return nil, err
	}
	opts := a.moveOptions()
	moved, err := a.s.q.MoveSessions(ctx, a.tx, sqlgen.MoveSessionsParams{
		ToState: string(a.t.To), MarkStarted: a.t.Phase == session.PhaseRun,
		ClearStarted: a.t.Phase == session.PhaseRestart || a.t.Phase == session.PhaseStart,
		Result:       string(opts), Ids: sessionUUIDs(ids), FromState: string(a.t.From), DesiredState: string(a.t.Desired),
	})
	if err != nil {
		return nil, fmt.Errorf("move the sessions: %w", err)
	}
	if a.t.Phase == session.PhaseKernelTerminated {
		if err := a.s.q.MarkBatchResult(ctx, a.tx, sessionUUIDs(moved)); err != nil {
			return nil, fmt.Errorf("set the result of the batch sessions: %w", err)
		}
		if err := a.remakeUserDirectories(ctx, moved); err != nil {
			return nil, err
		}
	}
	for _, id := range moved {
		a.changes.States = append(a.changes.States, a.sessionChange(id))
	}
	if a.t.From == session.StatePending {
		if err := a.s.q.DeleteWaitReasons(ctx, a.tx, sessionUUIDs(moved)); err != nil {
			return nil, fmt.Errorf("delete the wait reasons: %w", err)
		}
	}
	if a.t.To.Finished() {
		if err := a.releaseNetworks(ctx, moved); err != nil {
			return nil, err
		}
		if err := a.s.claim.ReleaseSessionFrontends(ctx, a.tx, moved); err != nil {
			return nil, fmt.Errorf("release the ingress frontends of the sessions: %w", err)
		}
	}
	return moved, nil
}

// remakeUserDirectories sets back to creating the user directories a kernel of the sessions
// refused to start with, and clears the observation and ends the attempt of the earlier
// operation, so that the worker requests the directory again (BEP-1100).
func (a *applying) remakeUserDirectories(ctx context.Context, ids []entity.SessionID) error {
	reset, err := a.s.q.RemakeUserDirectories(ctx, a.tx, sqlgen.RemakeUserDirectoriesParams{
		Marker:     kernelentrypoint.MismatchPrefix + string(kernelentrypoint.MountUserDirectory) + " ",
		SessionIds: sessionUUIDs(ids),
	})
	if err != nil {
		return fmt.Errorf("set the user directories back to creating: %w", err)
	}
	if len(reset) == 0 {
		return nil
	}
	uu := make([]uuid.UUID, len(reset))
	for i, d := range reset {
		uu[i] = d.UUID()
		a.changes.States = append(a.changes.States, history.StateChange{
			Target: directoryTarget(d), From: lifecycle.StateReady, To: vfolder.StateCreating, Phase: vfolder.PhaseResetUserDirectory,
		})
	}
	if err := a.s.q.ForgetUserDirectoryOperations(ctx, a.tx, uu); err != nil {
		return fmt.Errorf("forget the operations of the user directories: %w", err)
	}
	if err := a.s.q.EndUserDirectoryAttempts(ctx, a.tx, uu); err != nil {
		return fmt.Errorf("end the attempts of the user directories: %w", err)
	}
	a.directories = true
	return nil
}

// releaseNetworks requests the purge of the networks the ended sessions own. The network
// Machine deletes a network once no unfinished session names it, so the request does not wait
// for the other sessions.
func (a *applying) releaseNetworks(ctx context.Context, ids []entity.SessionID) error {
	nets, err := a.s.q.RequestOwnedNetworkPurge(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("request the purge of the networks of the sessions: %w", err)
	}
	for _, n := range nets {
		err := a.s.history.RecordDesiredState(ctx, a.tx, history.DesiredStateChange{
			Target: n.Runtime(), From: lifecycle.NoRequest, To: lifecycle.DesiredState(network.DesiredPurged),
		})
		if err != nil {
			return err
		}
	}
	if len(nets) > 0 {
		a.networks = true
	}
	return nil
}

// moveOptions is the result a transition gives the session.
func (a *applying) moveOptions() session.Result {
	switch a.t.Phase {
	case session.PhaseFail, session.PhaseExpireBatch:
		return session.ResultFailure
	}
	return ""
}

func (a *applying) sessionChange(id entity.SessionID) history.StateChange {
	c := history.StateChange{Target: id.Runtime(), From: sessionState(a.t.From), To: sessionState(a.t.To)}
	if r, ok := a.reasons[id]; ok {
		c.Result, c.Phase, c.ErrorCode, c.Message = history.ResultFailure, a.t.Phase, r.code, r.message
	}
	return c
}

// kernelEffect writes what the transition does to the kernels of the sessions, before the
// sessions move.
func (a *applying) kernelEffect(ctx context.Context, ids []entity.SessionID) error {
	switch a.t.Phase {
	case session.PhaseForceTerminate:
		all := append(holdingKernels(), string(session.KernelTerminating))
		return a.freeAndMove(ctx, ids, all, session.KernelTerminated)
	case session.PhaseCancel, session.PhaseStop:
		return a.freeAndMove(ctx, ids, []string{string(session.KernelPending)}, session.KernelCancelled)
	case session.PhaseBeginStop, session.PhaseBeginTerminate, session.PhaseKernelTerminated, session.PhaseExpireIdle:
		return a.moveKernels(ctx, ids, holdingKernels(), session.KernelTerminating)
	case session.PhaseFail:
		if err := a.failReasons(ctx, ids); err != nil {
			return err
		}
		return a.moveKernels(ctx, ids, holdingKernels(), session.KernelTerminating)
	case session.PhaseExpireBatch:
		for _, id := range ids {
			a.setReason(id, reason{code: codeBatchTimeout, message: "the batch session ran past its timeout"})
		}
		return a.moveKernels(ctx, ids, holdingKernels(), session.KernelTerminating)
	case session.PhaseCreate:
		return a.create(ctx, ids)
	case session.PhaseRestart, session.PhaseStart:
		return a.requeue(ctx, ids)
	case session.PhaseRun, session.PhaseStopped, session.PhaseTerminateStopped, session.PhaseTerminate, session.PhaseSchedule:
		return nil
	}
	return fmt.Errorf("no effect of the phase %s", a.t.Phase)
}

func (a *applying) setReason(id entity.SessionID, r reason) {
	if a.reasons == nil {
		a.reasons = map[entity.SessionID]reason{}
	}
	a.reasons[id] = r
}

// failReasons reads why the sessions fail: the reason the runtime gave up on a kernel, else the
// reason the user directory of the user failed in a vfolder the session mounts, or, for a session
// with neither, that it stayed in its state past the wait timeout, with the reason a kernel waits.
func (a *applying) failReasons(ctx context.Context, ids []entity.SessionID) error {
	rows, err := a.s.q.FailedReasons(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the failure reasons of the kernels: %w", err)
	}
	seen := map[entity.SessionID]bool{}
	for _, r := range rows {
		if seen[r.SessionID] {
			continue
		}
		seen[r.SessionID] = true
		code := r.ErrorCode
		if code == "" {
			code = codeRuntime
		}
		a.setReason(r.SessionID, reason{code: code, message: r.Message})
	}
	directories, err := a.s.q.UserDirectoryFailedReasons(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the failure reasons of the user directories: %w", err)
	}
	for _, r := range directories {
		if seen[r.SessionID] {
			continue
		}
		seen[r.SessionID] = true
		code := r.ErrorCode
		if code == "" {
			code = codeUserDirectory
		}
		msg := fmt.Sprintf("the user directory in the vfolder %s failed", r.VfolderID)
		if r.Message != "" {
			msg += ": " + r.Message
		}
		a.setReason(r.SessionID, reason{code: code, message: msg})
	}
	networks, err := a.s.q.NetworkFailedReasons(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the failure reasons of the networks: %w", err)
	}
	for _, r := range networks {
		if r.SessionID == nil || seen[*r.SessionID] {
			continue
		}
		id := *r.SessionID
		seen[id] = true
		a.setReason(id, reason{code: codeNetworkFailed, message: fmt.Sprintf("the network %s of the session failed", r.NetworkID)})
	}
	waits, err := a.s.q.WaitReasons(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the wait reasons of the kernels: %w", err)
	}
	waitOf := map[entity.SessionID]string{}
	for _, w := range waits {
		if _, ok := waitOf[w.SessionID]; !ok {
			waitOf[w.SessionID] = w.WaitReason
		}
	}
	directoryWaits, err := a.s.q.UserDirectoryWaits(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the user directories the sessions wait for: %w", err)
	}
	for _, w := range directoryWaits {
		if waitOf[w.SessionID] == "" {
			waitOf[w.SessionID] = fmt.Sprintf("%s: the user directory in the vfolder %s", waitUserDirectory, w.VfolderID)
		}
	}
	code := codePrepareTimeout
	if a.t.From == session.StateCreating {
		code = codeStartTimeout
	}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		msg := fmt.Sprintf("the session stayed in %s for longer than %s", a.t.From, a.waitTimeout)
		if w := waitOf[id]; w != "" {
			msg += ": " + w
		}
		a.setReason(id, reason{code: code, message: msg})
	}
	return nil
}

// moveKernels moves the current kernels of the sessions in one of the from states to the to
// state, and collects their history rows.
func (a *applying) moveKernels(ctx context.Context, ids []entity.SessionID, from []string, to session.KernelState) error {
	rows, err := a.s.q.MoveKernels(ctx, a.tx, sqlgen.MoveKernelsParams{
		ToState: string(to), SessionIds: sessionUUIDs(ids), FromStates: from,
	})
	if err != nil {
		return fmt.Errorf("move the kernels to %s: %w", to, err)
	}
	for _, r := range rows {
		a.changes.States = append(a.changes.States, history.StateChange{
			Target: kernelTarget(r.ID), From: lifecycle.State(r.FromState), To: kernelState(to),
		})
	}
	a.kernels = a.kernels || len(rows) > 0
	return nil
}

// freeAndMove locks the current kernels by id, frees their allocations and moves the kernels in
// the from states to the to state.
func (a *applying) freeAndMove(ctx context.Context, ids []entity.SessionID, from []string, to session.KernelState) error {
	if _, err := a.s.q.LockSessionKernels(ctx, a.tx, sessionUUIDs(ids)); err != nil {
		return fmt.Errorf("lock the kernels: %w", err)
	}
	ks, err := a.s.q.SessionKernels(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the kernels: %w", err)
	}
	kernelIDs := make([]uuid.UUID, 0, len(ks))
	for _, k := range ks {
		kernelIDs = append(kernelIDs, k.ID)
	}
	if err := a.s.q.FreeAllocations(ctx, a.tx, kernelIDs); err != nil {
		return fmt.Errorf("free the allocations: %w", err)
	}
	return a.moveKernels(ctx, ids, from, to)
}

// create moves the prepared kernels to creating and registers their runtime objects.
func (a *applying) create(ctx context.Context, ids []entity.SessionID) error {
	ks, err := a.s.q.SessionKernels(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("read the kernels: %w", err)
	}
	kernelIDs := make([]uuid.UUID, 0, len(ks))
	for _, k := range ks {
		kernelIDs = append(kernelIDs, k.ID)
	}
	if err := a.s.q.RegisterKernelObjects(ctx, a.tx, kernelIDs); err != nil {
		return fmt.Errorf("register the runtime objects of the kernels: %w", err)
	}
	// Here once for each kernel: its creation is asked again on every turn until it runs.
	if a.omitted, err = a.s.omittedAddresses(ctx, a.tx, ids); err != nil {
		return err
	}
	return a.moveKernels(ctx, ids, []string{string(session.KernelPrepared)}, session.KernelCreating)
}

// requeue retires the current kernels of the sessions and adds a pending kernel with the
// allocation of each, so the next run starts from the request.
func (a *applying) requeue(ctx context.Context, ids []entity.SessionID) error {
	old, err := a.s.q.RetireKernels(ctx, a.tx, sessionUUIDs(ids))
	if err != nil {
		return fmt.Errorf("retire the kernels: %w", err)
	}
	oldIDs := make([]uuid.UUID, 0, len(old))
	type key struct {
		group uuid.UUID
		idx   int32
	}
	byKey := make(map[key]uuid.UUID, len(old))
	for _, r := range old {
		oldIDs = append(oldIDs, r.ID)
		byKey[key{r.KernelGroupID, r.ClusterIdx}] = r.ID
	}
	added, err := a.s.q.InsertKernelsLike(ctx, a.tx, oldIDs)
	if err != nil {
		return fmt.Errorf("add the kernels of the next run: %w", err)
	}
	newIDs, from := make([]uuid.UUID, 0, len(added)), make([]uuid.UUID, 0, len(added))
	for _, r := range added {
		newIDs = append(newIDs, r.ID)
		from = append(from, byKey[key{r.KernelGroupID, r.ClusterIdx}])
		a.changes.States = append(a.changes.States, history.StateChange{Target: kernelTarget(r.ID), To: kernelState(session.KernelPending)})
	}
	if err := a.s.q.CopyAllocations(ctx, a.tx, sqlgen.CopyAllocationsParams{NewIds: newIDs, OldIds: from}); err != nil {
		return fmt.Errorf("add the allocations of the next run: %w", err)
	}
	a.kernels = a.kernels || len(added) > 0
	// The Service of the apps selects the main kernel of the next run once it runs.
	if err := a.s.claim.PendSessions(ctx, a.tx, ids); err != nil {
		return fmt.Errorf("pend the ingress frontends of the sessions: %w", err)
	}
	return nil
}
