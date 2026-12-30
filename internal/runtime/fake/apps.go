package fake

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/session"
)

// appKey is one app of one kernel.
type appKey struct {
	kernel string
	app    string
}

// StartApp starts the app of a running kernel. It answers the failure set with FailApp, and
// rejects a kernel that does not run.
func (k *Kernels) StartApp(ctx context.Context, r session.AppStartRequest) (session.AppReply, error) {
	if err := k.holdApps(ctx); err != nil {
		return session.AppReply{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	reply, err := k.appReply(r.AppTarget)
	if err == nil && !reply.Rejected && !reply.Failed {
		k.apps[appKey{kernel: r.Kernel.String(), app: r.AppName}] = r
	}
	return reply, err
}

// StopApp stops the app of a running kernel. It answers as StartApp does.
func (k *Kernels) StopApp(ctx context.Context, t session.AppTarget) (session.AppReply, error) {
	if err := k.holdApps(ctx); err != nil {
		return session.AppReply{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	reply, err := k.appReply(t)
	if err == nil && !reply.Rejected && !reply.Failed {
		delete(k.apps, appKey{kernel: t.Kernel.String(), app: t.AppName})
	}
	return reply, err
}

// holdApps waits for the channel set with HoldApps, or until ctx ends.
func (k *Kernels) holdApps(ctx context.Context) error {
	held := k.held()
	if held.release == nil {
		return nil
	}
	if held.entered != nil {
		held.entered <- struct{}{}
	}
	select {
	case <-held.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *Kernels) held() appHold {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.hold
}

// appReply is what a start or a stop of the target answers. The caller holds the lock.
func (k *Kernels) appReply(t session.AppTarget) (session.AppReply, error) {
	if err := k.takeFailure(); err != nil {
		return session.AppReply{}, err
	}
	name := t.Kernel.String()
	if cur, ok := k.kernels[name]; !ok || cur.state != session.ObservedRunning {
		return session.AppReply{Rejected: true, Code: session.AppCodeKernelEnded, Reason: "the kernel has ended"}, nil
	}
	if reason, ok := k.failedApps[appKey{kernel: name, app: t.AppName}]; ok {
		return session.AppReply{Failed: true, Reason: reason}, nil
	}
	return session.AppReply{}, nil
}

// appHold is what HoldApps set.
type appHold struct {
	entered chan<- struct{}
	release <-chan struct{}
}

// HoldApps makes every later start and stop of an app send on entered, when it is not nil, and
// then wait until release is closed, as an app that does not answer.
func (k *Kernels) HoldApps(entered chan<- struct{}, release <-chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.hold = appHold{entered: entered, release: release}
}

// FailApp makes the start and the stop of the app of the target answer that they failed with
// reason.
func (k *Kernels) FailApp(t session.AppTarget, reason string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.failedApps[appKey{kernel: t.Kernel.String(), app: t.AppName}] = reason
}

// RunningApp returns the request that started the app of the target, false when it is not
// running.
func (k *Kernels) RunningApp(t session.AppTarget) (session.AppStartRequest, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	r, ok := k.apps[appKey{kernel: t.Kernel.String(), app: t.AppName}]
	return r, ok
}
