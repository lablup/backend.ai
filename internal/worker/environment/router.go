package environment

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// SessionRouter is the session and kernel Runtime of the worker: it sends each request to the
// runtime of the environment the request names. Build it with NewSessionRouter.
type SessionRouter struct {
	reg *Registry
}

// NewSessionRouter returns the router on reg.
func NewSessionRouter(reg *Registry) *SessionRouter { return &SessionRouter{reg: reg} }

// PrepareKernel sends the request to the runtime of its environment.
func (s *SessionRouter) PrepareKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	return s.send(ctx, r, func(e *entry) (session.Reply, error) { return e.env.Kernels().PrepareKernel(ctx, r) })
}

// CreateKernel sends the request to the runtime of its environment.
func (s *SessionRouter) CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	return s.send(ctx, r, func(e *entry) (session.Reply, error) { return e.env.Kernels().CreateKernel(ctx, r) })
}

func (s *SessionRouter) send(ctx context.Context, r session.KernelRequest, call func(*entry) (session.Reply, error)) (session.Reply, error) {
	e, err := s.reg.target(r.EnvironmentID)
	if err != nil {
		return session.Reply{}, err
	}
	var reply session.Reply
	err = e.do(ctx, func() error {
		var callErr error
		reply, callErr = call(e)
		return callErr
	})
	return reply, err
}

// TerminateKernel asks every runtime to terminate the kernel: the request carries no
// environment and a runtime that does not know the kernel succeeds. It returns the errors of
// the runtimes that failed.
func (s *SessionRouter) TerminateKernel(ctx context.Context, name string) error {
	var errs []error
	for _, e := range s.reg.all() {
		errs = append(errs, e.do(ctx, func() error { return e.env.Kernels().TerminateKernel(ctx, name) }))
	}
	return errors.Join(errs...)
}

// Observe asks every runtime for the report of each kernel of names and merges the answers: a
// state a runtime knows wins over absent, and of two known states the later report wins. It
// fails when any runtime fails.
func (s *SessionRouter) Observe(ctx context.Context, names []string) ([]session.KernelReport, error) {
	merged := make(map[string]session.KernelReport, len(names))
	for _, e := range s.reg.all() {
		var reports []session.KernelReport
		err := e.do(ctx, func() error {
			var callErr error
			reports, callErr = e.env.Kernels().Observe(ctx, names)
			return callErr
		})
		if err != nil {
			return nil, err
		}
		for _, r := range reports {
			if cur, ok := merged[r.Name]; !ok || betterKernelReport(r, cur) {
				merged[r.Name] = r
			}
		}
	}
	out := make([]session.KernelReport, 0, len(merged))
	for _, name := range names {
		if r, ok := merged[name]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// betterKernelReport reports whether r replaces cur: a known state over absent, then the later
// report, then one with a wait reason over one without.
func betterKernelReport(r, cur session.KernelReport) bool {
	switch {
	case (r.State == session.ObservedAbsent) != (cur.State == session.ObservedAbsent):
		return cur.State == session.ObservedAbsent
	case !r.At.Equal(cur.At):
		return r.At.After(cur.At)
	default:
		return cur.WaitReason == "" && r.WaitReason != ""
	}
}

// NetworkRouter is the network Runtime of the worker. Build it with NewNetworkRouter.
type NetworkRouter struct {
	reg *Registry
}

// NewNetworkRouter returns the router on reg.
func NewNetworkRouter(reg *Registry) *NetworkRouter { return &NetworkRouter{reg: reg} }

// CreateNetwork creates the network in the default environment: a network request names no
// environment.
func (n *NetworkRouter) CreateNetwork(ctx context.Context, r network.Request) (network.Reply, error) {
	e, err := n.reg.target(nil)
	if err != nil {
		return network.Reply{}, err
	}
	var reply network.Reply
	err = e.do(ctx, func() error {
		var callErr error
		reply, callErr = e.env.Networks().CreateNetwork(ctx, r)
		return callErr
	})
	return reply, err
}

// PurgeNetwork asks every runtime to delete the network. It returns the errors of the runtimes
// that failed.
func (n *NetworkRouter) PurgeNetwork(ctx context.Context, name string) error {
	var errs []error
	for _, e := range n.reg.all() {
		errs = append(errs, e.do(ctx, func() error { return e.env.Networks().PurgeNetwork(ctx, name) }))
	}
	return errors.Join(errs...)
}

// Observe asks every runtime for the report of each network of names and merges the answers: a
// state a runtime knows wins over absent. It fails when any runtime fails.
func (n *NetworkRouter) Observe(ctx context.Context, names []string) ([]network.Report, error) {
	merged := make(map[string]network.Report, len(names))
	for _, e := range n.reg.all() {
		var reports []network.Report
		err := e.do(ctx, func() error {
			var callErr error
			reports, callErr = e.env.Networks().Observe(ctx, names)
			return callErr
		})
		if err != nil {
			return nil, err
		}
		for _, r := range reports {
			if cur, ok := merged[r.Name]; !ok || (cur.State == network.ObservedAbsent && r.State != network.ObservedAbsent) {
				merged[r.Name] = r
			}
		}
	}
	out := make([]network.Report, 0, len(merged))
	for _, name := range names {
		if r, ok := merged[name]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}
