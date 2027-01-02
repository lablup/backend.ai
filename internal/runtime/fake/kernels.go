package fake

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// kernel is what the runtime holds of one kernel.
type kernel struct {
	state    session.ObservedState
	agent    entity.AgentID
	exitCode *int32
	waitFor  string
	// health is nil for a kernel with no health check.
	health *session.KernelHealth
	// role is the cluster role of the request that created the kernel.
	role string
	// replica is the labels of the Pod, nil when it has none. They go with the Pod.
	replica *appaddress.Replica
}

// healthOf is the health a new kernel of the request starts with.
func healthOf(r session.KernelRequest) *session.KernelHealth {
	if r.HealthCheck == nil {
		return nil
	}
	h := session.KernelUnhealthy
	return &h
}

// Kernels is the fake runtime of kernels. Build it with NewKernels.
type Kernels struct {
	mu         sync.Mutex
	kernels    map[string]kernel
	creates    map[string]int
	terminates map[string]int
	// released are the runs of the successful ReleaseSession calls, in their order.
	released []entity.SessionRun
	reject   map[string]session.Reply
	runOn    map[string]entity.AgentID
	failNext error
	// holdPrepare is the reason kernels wait in preparation: set, PrepareKernel takes the request
	// and the kernel is never reported prepared.
	holdPrepare string
	// apps are the running apps, failedApps the ones that answer a failure.
	apps       map[appKey]session.AppStartRequest
	failedApps map[appKey]string
	hold       appHold
}

// NewKernels returns an empty runtime.
func NewKernels() *Kernels {
	return &Kernels{
		kernels: map[string]kernel{}, creates: map[string]int{}, terminates: map[string]int{},
		reject: map[string]session.Reply{}, runOn: map[string]entity.AgentID{},
		apps: map[appKey]session.AppStartRequest{}, failedApps: map[appKey]string{},
	}
}

// PrepareKernel records the kernel as prepared on the agent of the request. After HoldPrepare
// it records the kernel as absent with the wait reason, so it is never reported prepared.
func (k *Kernels) PrepareKernel(_ context.Context, r session.KernelRequest) (session.Reply, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return session.Reply{}, err
	}
	if reply, ok := k.reject[r.Name]; ok {
		return reply, nil
	}
	if _, ok := k.kernels[r.Name]; !ok {
		if k.holdPrepare != "" {
			k.kernels[r.Name] = kernel{state: session.ObservedAbsent, agent: r.AgentID, waitFor: k.holdPrepare}
			return session.Reply{}, nil
		}
		k.kernels[r.Name] = kernel{state: session.ObservedPrepared, agent: r.AgentID}
	}
	return session.Reply{}, nil
}

// CreateKernel starts the kernel on the agent of the request, or on the agent RunOn gave. A
// kernel that exists is left as it is.
func (k *Kernels) CreateKernel(_ context.Context, r session.KernelRequest) (session.Reply, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return session.Reply{}, err
	}
	k.creates[r.Name]++
	if reply, ok := k.reject[r.Name]; ok {
		return reply, nil
	}
	cur, ok := k.kernels[r.Name]
	if ok && cur.state != session.ObservedPrepared {
		return session.Reply{}, nil
	}
	agent := r.AgentID
	if other, ok := k.runOn[r.Name]; ok {
		agent = other
	}
	k.kernels[r.Name] = kernel{state: session.ObservedRunning, agent: agent, health: healthOf(r), role: r.ClusterRole}
	return session.Reply{}, nil
}

// TerminateKernel ends the kernel with exit code 0. A kernel the runtime does not know is left out.
func (k *Kernels) TerminateKernel(_ context.Context, name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return err
	}
	k.terminates[name]++
	if cur, ok := k.kernels[name]; ok && cur.state != session.ObservedTerminated {
		zero := int32(0)
		cur.state, cur.exitCode = session.ObservedTerminated, &zero
		k.kernels[name] = cur
	}
	return nil
}

// ReleaseSession records the run. The fake keeps nothing of a run.
func (k *Kernels) ReleaseSession(_ context.Context, run entity.SessionRun) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return err
	}
	k.released = append(k.released, run)
	return nil
}

// Observe returns the report of each kernel of names.
func (k *Kernels) Observe(_ context.Context, names []string) ([]session.KernelReport, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]session.KernelReport, 0, len(names))
	for _, n := range names {
		cur, ok := k.kernels[n]
		if !ok {
			out = append(out, session.KernelReport{Name: n, State: session.ObservedAbsent, At: now})
			continue
		}
		agent := cur.agent
		out = append(out, session.KernelReport{Name: n, State: cur.state, AgentID: &agent, ExitCode: cur.exitCode, WaitReason: cur.waitFor, At: now})
	}
	return out, nil
}

// ObserveHealth returns the health of each kernel of names that was created with a health check.
// A kernel that does not run is unhealthy.
func (k *Kernels) ObserveHealth(_ context.Context, names []string) ([]session.KernelHealthReport, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.takeFailure(); err != nil {
		return nil, err
	}
	now := time.Now()
	var out []session.KernelHealthReport
	for _, n := range names {
		cur, ok := k.kernels[n]
		if !ok || cur.health == nil {
			continue
		}
		health := *cur.health
		if cur.state != session.ObservedRunning {
			health = session.KernelUnhealthy
		}
		out = append(out, session.KernelHealthReport{Name: n, Health: health, At: now})
	}
	return out, nil
}

// SetHealth sets what the application of a kernel with a health check answers.
func (k *Kernels) SetHealth(name string, health session.KernelHealth) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	cur, ok := k.kernels[name]
	if !ok || cur.health == nil {
		return errors.New("fake runtime: no kernel with a health check " + name)
	}
	cur.health = &health
	k.kernels[name] = cur
	return nil
}

// pod reports whether the kernel has a Pod, and its role. A prepared kernel has none yet, and a
// released one none any more.
func (k *Kernels) pod(name string) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kernels[name].role, k.hasPod(name)
}

func (k *Kernels) hasPod(name string) bool {
	cur, ok := k.kernels[name]
	return ok && (cur.state == session.ObservedRunning || cur.state == session.ObservedTerminated && k.terminates[name] == 0)
}

// label puts the labels on the Pod of the kernel, when it has one.
func (k *Kernels) label(replica appaddress.Replica) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.hasPod(replica.Kernel) {
		return
	}
	cur := k.kernels[replica.Kernel]
	cur.replica = &replica
	k.kernels[replica.Kernel] = cur
}

// labels returns the labels of the Pod of the kernel.
func (k *Kernels) labels(name string) (appaddress.Replica, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	cur := k.kernels[name]
	if cur.replica == nil || !k.hasPod(name) {
		return appaddress.Replica{}, false
	}
	return *cur.replica, true
}

// takeFailure returns the failure set with FailNext, once. The caller holds the lock.
func (k *Kernels) takeFailure() error {
	err := k.failNext
	k.failNext = nil
	return err
}

// FailNext makes the next call fail with err, as a runtime that is not reachable.
func (k *Kernels) FailNext(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.failNext = err
}

// HoldPrepare makes PrepareKernel take the request of every kernel and never report it
// prepared: the kernel waits with reason, as a runtime whose image pull does not finish. An
// empty reason ends the hold for the kernels prepared from then on.
func (k *Kernels) HoldPrepare(reason string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.holdPrepare = reason
}

// Reject makes the requests for the kernel name answer with reply, whose Rejected is true.
func (k *Kernels) Reject(name, code, message string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.reject[name] = session.Reply{Rejected: true, Code: code, Message: message}
}

// RunOn makes the kernel name start on agent instead of the agent it was placed on.
func (k *Kernels) RunOn(name string, agent entity.AgentID) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.runOn[name] = agent
}

// Kill ends the kernel with the exit code, as a kernel that exits on its own.
func (k *Kernels) Kill(name string, exitCode int32) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	cur, ok := k.kernels[name]
	if !ok {
		return errors.New("fake runtime: unknown kernel " + name)
	}
	cur.state, cur.exitCode = session.ObservedTerminated, &exitCode
	k.kernels[name] = cur
	return nil
}

// Disappear removes the kernel, so the runtime does not know it any more.
func (k *Kernels) Disappear(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.kernels, name)
}

// Creates returns the number of create requests the runtime got for the kernel.
func (k *Kernels) Creates(name string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.creates[name]
}

// Terminates returns the number of terminate requests the runtime got for the kernel.
func (k *Kernels) Terminates(name string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.terminates[name]
}

// Released returns the runs released, in the order of the calls.
func (k *Kernels) Released() []entity.SessionRun {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.released)
}

// State returns the state of the kernel, absent when the runtime does not know it.
func (k *Kernels) State(name string) session.ObservedState {
	k.mu.Lock()
	defer k.mu.Unlock()
	cur, ok := k.kernels[name]
	if !ok {
		return session.ObservedAbsent
	}
	return cur.state
}

// ConfirmAbsent reads each kernel as Observe does.
func (k *Kernels) ConfirmAbsent(ctx context.Context, names []string) ([]session.KernelAbsence, error) {
	reports, err := k.Observe(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]session.KernelAbsence, len(reports))
	for i, r := range reports {
		out[i] = session.KernelAbsence{Name: r.Name, Absent: r.State == session.ObservedAbsent}
	}
	return out, nil
}

// ConfirmAbsent reads each kernel of targets.
func (k TargetedKernels) ConfirmAbsent(ctx context.Context, targets []session.KernelTarget) ([]session.KernelAbsence, error) {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return k.Kernels.ConfirmAbsent(ctx, names)
}

// TargetedKernels is Kernels as the Runtime of the session Machine, whose calls name the
// execution environment of each kernel. The fake has one runtime, so it takes the name of the
// target and ignores the environment.
type TargetedKernels struct{ *Kernels }

// NewTargetedKernels returns an empty runtime.
func NewTargetedKernels() TargetedKernels { return TargetedKernels{NewKernels()} }

// TerminateKernel ends the kernel of the target.
func (k TargetedKernels) TerminateKernel(ctx context.Context, t session.KernelTarget) error {
	return k.Kernels.TerminateKernel(ctx, t.Name)
}

// ReleaseSession releases the run of the target.
func (k TargetedKernels) ReleaseSession(ctx context.Context, t session.KernelTarget) error {
	if t.Run == nil {
		return nil
	}
	return k.Kernels.ReleaseSession(ctx, *t.Run)
}

// Observe returns the report of each kernel of targets.
func (k TargetedKernels) Observe(ctx context.Context, targets []session.KernelTarget) ([]session.KernelReport, error) {
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	return k.Kernels.Observe(ctx, names)
}
