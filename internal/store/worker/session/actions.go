package workersession

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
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
	case a.Phase == session.PhasePrepareKernels:
		ids, err = s.q.PrepareKernelsCandidates(ctx, s.pool, sqlgen.PrepareKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseCreateKernels:
		ids, err = s.q.CreateKernelsCandidates(ctx, s.pool, sqlgen.CreateKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseTerminateKernels && a.State == session.StateStopping:
		ids, err = s.q.TerminateStoppingKernelsCandidates(ctx, s.pool, sqlgen.TerminateStoppingKernelsCandidatesParams{
			Skip: sk, Phase: phaseOf(a.Phase), BaseSeconds: bs, MaxSeconds: ms, MaxExponent: maxExponent, Lim: lim(a.Limit),
		})
	case a.Phase == session.PhaseTerminateKernels && a.State == session.StateTerminating:
		ids, err = s.q.TerminateTerminatingKernelsCandidates(ctx, s.pool, sqlgen.TerminateTerminatingKernelsCandidatesParams{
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

// PrepareRequests returns the kernel specs of the kernels of the sessions that wait for their
// preparation, and registers the runtime object of each kernel in the same transaction.
func (s *Store) PrepareRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRequest, error) {
	var out []session.KernelRequest
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = s.kernelSpecs(ctx, tx, specScan{ids: ids, state: session.KernelPreparing, hidden: allObserved()})
		if err != nil {
			return err
		}
		kernels := make([]uuid.UUID, 0, len(out))
		for _, r := range out {
			kernels = append(kernels, r.Kernel.UUID())
		}
		if err := s.q.RegisterKernelObjects(ctx, tx, kernels); err != nil {
			return fmt.Errorf("register the runtime objects: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the kernel specs to prepare: %w", err)
	}
	return out, nil
}

// KernelRequests returns the kernel specs of the kernels of the sessions that wait for their
// creation, with no report that they run.
func (s *Store) KernelRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRequest, error) {
	out, err := s.kernelSpecs(ctx, s.pool, specScan{
		ids: ids, state: session.KernelCreating,
		hidden: []string{string(session.ObservedRunning), string(session.ObservedTerminated), string(session.ObservedFailed)},
	})
	if err != nil {
		return nil, fmt.Errorf("read the kernel specs to create: %w", err)
	}
	return out, nil
}

// allObserved returns every observed state, which hides the kernel that has a report.
func allObserved() []string {
	return []string{
		string(session.ObservedPrepared), string(session.ObservedRunning), string(session.ObservedTerminated),
		string(session.ObservedFailed), string(session.ObservedAbsent),
	}
}

// nodeNames returns the nodes of the agents of a cluster environment, leaving out a name that is
// not one of an agent of its node.
func nodeNames(environment string, agents []string) []string {
	var out []string
	for _, a := range agents {
		if node, ok := strings.CutPrefix(a, executionenvironment.ClusterAgentName(environment, "")); ok {
			out = append(out, node)
		}
	}
	return out
}

// specScan selects the kernels of the sessions ids in state, leaving out those whose observed
// state is in hidden.
type specScan struct {
	ids    []entity.SessionID
	state  session.KernelState
	hidden []string
}

// kernelSpecs reads the kernel specs the scan selects. VolumePath is the relative path the Storage
// Proxy reported for the vfolder, empty for a vfolder that has none, and DataGID is nil until the
// runtime config provides it.
func (s *Store) kernelSpecs(ctx context.Context, db sqlgen.DBTX, sc specScan) ([]session.KernelRequest, error) {
	rows, err := s.q.KernelSpecs(ctx, db, sqlgen.KernelSpecsParams{SessionIds: sessionUUIDs(sc.ids), State: string(sc.state), HiddenStates: sc.hidden})
	if err != nil {
		return nil, fmt.Errorf("read the kernels: %w", err)
	}
	kernels := make([]uuid.UUID, 0, len(rows))
	groups := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		kernels = append(kernels, r.ID)
		groups = append(groups, r.KernelGroupID)
	}
	slots, err := s.q.KernelSlots(ctx, db, kernels)
	if err != nil {
		return nil, fmt.Errorf("read the resource slots: %w", err)
	}
	environ, err := s.q.KernelGroupEnviron(ctx, db, groups)
	if err != nil {
		return nil, fmt.Errorf("read the environment: %w", err)
	}
	mounts, err := s.q.KernelGroupMounts(ctx, db, groups)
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
		kind := session.MountVFolder
		if r.UserDirectory {
			kind = session.MountUserDirectory
		}
		mountsOf[r.KernelGroupID] = append(mountsOf[r.KernelGroupID], session.KernelMount{
			Kind:      kind,
			VFolderID: r.VfolderID, VolumeID: r.StorageVolumeID, VolumePath: r.RelativePath.String, Subpath: r.Subpath, Destination: r.MountDestination, Permission: r.MountPerm,
		})
	}
	out := make([]session.KernelRequest, 0, len(rows))
	for _, r := range rows {
		if r.AgentID == nil {
			continue
		}
		req := session.KernelRequest{
			Name: kernelName(r.ID), Kernel: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID, SessionName: r.SessionName,
			SessionType: session.Kind(r.SessionType), RuntimePath: r.RuntimePath, Apps: kernelApps(r),
			AgentID: *r.AgentID, Image: r.Image, Architecture: r.Architecture,
			Resources: slotsOf[r.ID], CudaDevices: r.CudaDevices, CudaDeviceMemory: r.CudaDeviceMemory, Environ: maps.Clone(environOf[r.KernelGroupID]), Mounts: mountsOf[r.KernelGroupID],
			RunsImageCommand: r.RunsImageCommand, ImageCommand: r.ImageCommand,
			PreopenPorts: r.PreopenPorts, RevisionPorts: r.RevisionPorts, SupplementaryGID: r.SupplementaryGids,
			ClusterMode: session.ClusterMode(r.ClusterMode), ClusterSize: r.ClusterSize, ClusterRole: r.Role,
			ClusterIdx: r.ClusterIdx, LocalRank: r.LocalRank, ClusterHostname: r.ClusterHostname,
			NetworkID: r.NetworkID, ProjectID: r.ProjectID, DomainID: r.DomainID, OwnerID: r.UserID, ResourceGroupID: r.ResourceGroupID, UseSudo: r.UseSudo, EnvironmentID: r.ExecutionEnvironmentID,
			NodeLabelKey: r.NodeLabelKey, NodeLabelValues: r.NodeLabelValues,
			ExcludedNodes: nodeNames(r.EnvironmentName, r.OtherGroupAgents),
			Device:        kernelDevice(r),
		}
		// The columns of the health check are all NULL or none is.
		if r.HealthCheckPort.Valid {
			req.HealthCheck = &session.HealthCheck{
				Port: r.HealthCheckPort.Int32, Path: r.HealthCheckPath.String, Interval: r.HealthCheckInterval.Float64,
				MaxRetries: r.HealthCheckMaxRetries.Int32, InitialDelay: r.HealthCheckInitialDelay.Float64,
				MaxWaitTime: r.HealthCheckMaxWaitTime.Float64, ExpectedStatusCode: r.HealthCheckExpectedStatusCode.Int32,
			}
		}
		// Both columns are NULL or neither is.
		if r.MetricsPort.Valid {
			req.Metrics = &metricsendpoint.Endpoint{Port: r.MetricsPort.Int32, Path: r.MetricsPath.String}
		}
		if r.DeploymentID != uuid.Nil {
			id := entity.NewID[entity.DeploymentKind](r.DeploymentID)
			req.DeploymentID = &id
		}
		if r.RegistryID != uuid.Nil {
			id := entity.NewID[entity.ContainerRegistryKind](r.RegistryID)
			req.RegistryID = &id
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
	return s.addComponentEnviron(ctx, db, out)
}

// kernelApps are the apps of the session of the row, none for a kernel other than the main one.
func kernelApps(r sqlgen.KernelSpecsRow) []session.App {
	var out []session.App
	for i, name := range r.AppNames {
		out = append(out, session.App{Name: name, Protocol: session.AppProtocol(r.AppProtocols[i]), Port: r.AppPorts[i]})
	}
	return out
}

// kernelDevice is the GPU the kernel of the row was placed for, nil when it has no device memory.
func kernelDevice(r sqlgen.KernelSpecsRow) *session.KernelDevice {
	if r.DeviceMemory == 0 {
		return nil
	}
	d := &session.KernelDevice{Memory: r.DeviceMemory}
	if r.HasDeviceModel {
		d.Model = &session.KernelDeviceModel{}
		for i, name := range r.ModelNames {
			d.Model.Names = append(d.Model.Names, session.DeviceModelName{Driver: r.ModelDrivers[i], Name: name})
		}
	}
	return d
}

// TerminateRequests returns the kernels of the sessions whose termination the runtime has not
// reported.
func (s *Store) TerminateRequests(ctx context.Context, ids []entity.SessionID) ([]session.KernelRef, error) {
	rows, err := s.q.TerminatingKernels(ctx, s.pool, sessionUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the kernels to terminate: %w", err)
	}
	out := make([]session.KernelRef, 0, len(rows))
	for _, r := range rows {
		out = append(out, session.KernelRef{Kernel: entity.NewFieldID[entity.KernelKind](r.ID), SessionID: r.SessionID, EnvironmentID: r.ExecutionEnvironmentID})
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
		if phase == session.PhaseTerminateKernels {
			var done []uuid.UUID
			for _, a := range answers {
				if a.Err == "" && !a.Reply.Rejected {
					done = append(done, a.Kernel.UUID())
				}
			}
			if err := s.q.MarkTerminationReleased(ctx, tx, done); err != nil {
				return fmt.Errorf("mark the kernels released: %w", err)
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
// object and are not in o.Skip, leaving out the kernels within the backoff of a failure and,
// unless o.State is terminating, the kernels observed failed.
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

// ReleaseCandidates returns at most o.Limit kernels in the state terminated whose release is not
// recorded, leaving out the kernels in o.Skip, the main kernel of a run with another kernel not
// released, those within the backoff of a failure of the release and those that ended on their
// own less than Options.ReleaseGrace ago while a log data source is registered.
func (s *Store) ReleaseCandidates(ctx context.Context, o session.ObserveScan) ([]entity.KernelID, error) {
	rows, err := s.q.ReleaseCandidates(ctx, s.pool, sqlgen.ReleaseCandidatesParams{
		Skip: kernelUUIDs(o.Skip), Phase: phaseOf(session.PhaseRelease),
		BaseSeconds: o.Base.Seconds(), MaxSeconds: o.Maximum.Seconds(), MaxExponent: maxExponent, Lim: lim(o.Limit),
		GraceSeconds: s.releaseGrace.Seconds(),
	})
	if err != nil {
		return nil, fmt.Errorf("find the kernels to release: %w", err)
	}
	return kernelIDs(rows), nil
}

// MarkReleased records that the deletion of what the kernels of ids, and the runs of the main
// ones, left was requested and succeeded.
func (s *Store) MarkReleased(ctx context.Context, ids []entity.KernelID) error {
	if err := s.q.MarkReleased(ctx, s.pool, kernelUUIDs(ids)); err != nil {
		return fmt.Errorf("mark the kernels released: %w", err)
	}
	return nil
}

// RecordObservations records what the runtime reports of kernels, and returns the kernels whose
// observed state changed.
func (s *Store) RecordObservations(ctx context.Context, reports []session.KernelReport) ([]entity.KernelID, error) {
	var changed []entity.KernelID
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var devices []deviceRow
		for _, r := range reports {
			obs := session.KernelObserved{ExitCode: r.ExitCode, WaitReason: r.WaitReason}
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
			if res.Applied {
				devices = append(devices, deviceRows(res.Target.UUID, r)...)
			}
		}
		return s.recordDevices(ctx, tx, devices)
	})
	if err != nil {
		return nil, fmt.Errorf("record the observations: %w", err)
	}
	return changed, nil
}

// KernelTargets returns the target of each kernel of ids that exists: its name in the runtime and
// the execution environment of its agent.
func (s *Store) KernelTargets(ctx context.Context, ids []entity.KernelID) ([]session.KernelTarget, error) {
	rows, err := s.q.KernelEnvironments(ctx, s.pool, kernelUUIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("read the environments of the kernels: %w", err)
	}
	out := make([]session.KernelTarget, 0, len(rows))
	for _, r := range rows {
		t := session.KernelTarget{Name: r.ID.String(), EnvironmentID: r.ExecutionEnvironmentID, NoAgent: r.NoAgent}
		if r.IsMain {
			t.Run = &entity.SessionRun{Session: r.SessionID, MainKernel: entity.NewFieldID[entity.KernelKind](r.ID)}
		}
		out = append(out, t)
	}
	return out, nil
}
