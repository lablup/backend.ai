package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/routine"
)

// SessionRouter is the session and kernel Runtime of the worker: it sends each call to the
// runtime of the environment the call names. Build it with NewSessionRouter.
type SessionRouter struct {
	reg *Registry
}

// NewSessionRouter returns the router on reg.
func NewSessionRouter(reg *Registry) *SessionRouter { return &SessionRouter{reg: reg} }

// PrepareKernel sends the request to the runtime of its environment.
func (s *SessionRouter) PrepareKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	return s.send(ctx, r, func(k KernelRuntime) (session.Reply, error) { return k.PrepareKernel(ctx, r) })
}

// CreateKernel sends the request to the runtime of its environment.
func (s *SessionRouter) CreateKernel(ctx context.Context, r session.KernelRequest) (session.Reply, error) {
	return s.send(ctx, r, func(k KernelRuntime) (session.Reply, error) { return k.CreateKernel(ctx, r) })
}

func (s *SessionRouter) send(ctx context.Context, r session.KernelRequest, call func(KernelRuntime) (session.Reply, error)) (session.Reply, error) {
	e, err := s.reg.target(r.EnvironmentID)
	if err != nil {
		return session.Reply{}, err
	}
	var reply session.Reply
	err = e.do(ctx, func() error {
		var callErr error
		reply, callErr = call(e.env.Kernels())
		return callErr
	})
	return reply, err
}

// TerminateKernel sends the request to the runtime of the environment of the target. An
// environment that is not registered is an error to retry, for this kernel only.
func (s *SessionRouter) TerminateKernel(ctx context.Context, t session.KernelTarget) error {
	e, err := s.reg.target(t.EnvironmentID)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return e.env.Kernels().TerminateKernel(ctx, t.Name) })
}

// Observe groups the targets by environment and asks the runtime of each environment, in
// parallel, for the kernels of its group. The kernels of an environment that is not registered, or
// whose runtime failed or is not synced, are left out of the answer: they are not absent. It
// fails when a call failed and no environment answered.
func (s *SessionRouter) Observe(ctx context.Context, targets []session.KernelTarget) ([]session.KernelReport, error) {
	groups := make(map[string]*group[session.KernelReport], len(targets))
	var order []*group[session.KernelReport]
	for _, t := range targets {
		g := groupFor(groups, &order, t.EnvironmentID)
		g.names = append(g.names, t.Name)
	}
	reports, err := observeGroups(ctx, s.reg, order, func(e *entry, names []string) ([]session.KernelReport, error) {
		return e.env.Kernels().Observe(ctx, names)
	})
	return reports, err
}

// NetworkRouter is the network Runtime of the worker. Build it with NewNetworkRouter.
type NetworkRouter struct {
	reg *Registry
}

// NewNetworkRouter returns the router on reg.
func NewNetworkRouter(reg *Registry) *NetworkRouter { return &NetworkRouter{reg: reg} }

// CreateNetwork creates the network in the runtime of the environment of the request.
func (n *NetworkRouter) CreateNetwork(ctx context.Context, r network.Request) (network.Reply, error) {
	e, err := n.reg.target(r.EnvironmentID)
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

// PurgeNetwork deletes the network in the runtime of the environment of the target.
func (n *NetworkRouter) PurgeNetwork(ctx context.Context, t network.Target) error {
	e, err := n.reg.target(t.EnvironmentID)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return e.env.Networks().PurgeNetwork(ctx, t.Name) })
}

// Observe groups the targets by environment and asks each runtime for its group, as
// SessionRouter.Observe does.
func (n *NetworkRouter) Observe(ctx context.Context, targets []network.Target) ([]network.Report, error) {
	groups := make(map[string]*group[network.Report], len(targets))
	var order []*group[network.Report]
	for _, t := range targets {
		g := groupFor(groups, &order, t.EnvironmentID)
		g.names = append(g.names, t.Name)
	}
	return observeGroups(ctx, n.reg, order, func(e *entry, names []string) ([]network.Report, error) {
		return e.env.Networks().Observe(ctx, names)
	})
}

// group is the names of one environment in an observe, and the answer of its runtime.
type group[T any] struct {
	env   *entity.ExecutionEnvironmentID
	names []string
	out   []T
	err   error
	// skipped is set when the environment cannot answer.
	skipped bool
}

// groupFor returns the group of the environment, adding it to order when it is new.
func groupFor[T any](groups map[string]*group[T], order *[]*group[T], env *entity.ExecutionEnvironmentID) *group[T] {
	key := ""
	if env != nil {
		key = env.String()
	}
	g, ok := groups[key]
	if !ok {
		g = &group[T]{env: env}
		groups[key] = g
		*order = append(*order, g)
	}
	return g
}

// observeGroups asks the runtime of each group, in parallel and within the call limit of the
// environment, and returns the answers of the groups that answered. A group whose environment
// cannot answer is left out of the answer, so its kernels are never read as absent: an
// environment that is not registered, a request that names no environment in a worker with no
// default one, and a Watcher that is not synced yet. A group whose call failed is logged and left
// out too. It returns an error when a call failed and no group answered.
func observeGroups[T any](ctx context.Context, reg *Registry, groups []*group[T], call func(*entry, []string) ([]T, error)) ([]T, error) {
	g, _ := routine.NewGroup(ctx)
	for _, grp := range groups {
		g.Go(&observeJob[T]{reg: reg, group: grp, call: call})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("observe the execution environments: %w", err)
	}
	var out []T
	var errs []error
	answered := false
	for _, grp := range groups {
		switch {
		case grp.err != nil:
			errs = append(errs, grp.err)
		case grp.skipped:
		default:
			answered = true
			out = append(out, grp.out...)
		}
	}
	if len(errs) > 0 && !answered {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

// observeJob asks one environment. Its failure is kept in the group, not returned, so the
// other environments are unaffected.
type observeJob[T any] struct {
	reg   *Registry
	group *group[T]
	call  func(*entry, []string) ([]T, error)
}

func (j *observeJob[T]) Name() string { return "observe execution environment" }

func (j *observeJob[T]) Run(ctx context.Context) error {
	g := j.group
	e, err := j.reg.target(g.env)
	switch {
	case err != nil:
		g.skipped = true
		slog.WarnContext(ctx, "the execution environment cannot answer; its kernels are left out of the observation", "kernels", len(g.names), "error", err)
		return nil
	case !synced(e.env):
		g.skipped = true
		return nil
	}
	err = e.do(ctx, func() error {
		var callErr error
		g.out, callErr = j.call(e, g.names)
		return callErr
	})
	if err != nil {
		g.err = err
		slog.WarnContext(ctx, "observe the execution environment failed; its kernels are left out", "kernels", len(g.names), "error", err)
	}
	return nil
}

// synced reports whether env can answer: it is not a Watcher, or its cache is filled.
func synced(env Environment) bool {
	w, ok := env.(Watcher)
	return !ok || w.Synced()
}
