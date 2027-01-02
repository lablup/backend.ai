package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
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
// environment that is not registered is an error to retry, for this kernel only. A kernel that
// ended and has no environment, when there is no default runtime, has nothing to delete: the call
// succeeds.
func (s *SessionRouter) TerminateKernel(ctx context.Context, t session.KernelTarget) error {
	if t.Ended && s.holdsNothing(t) {
		return nil
	}
	e, err := s.reg.target(t.EnvironmentID)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return e.env.Kernels().TerminateKernel(ctx, t.Name) })
}

// ReleaseSession sends the release of the run of the target to the runtime of the environment of
// the target. The errors and the target with no environment are those of the TerminateKernel of a
// kernel that ended. A target with no run has nothing to release.
func (s *SessionRouter) ReleaseSession(ctx context.Context, t session.KernelTarget) error {
	if t.Run == nil || s.holdsNothing(t) {
		return nil
	}
	e, err := s.reg.target(t.EnvironmentID)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return e.env.Kernels().ReleaseSession(ctx, *t.Run) })
}

// holdsNothing reports whether no runtime can hold anything of the target: it has no environment
// and the worker has no default runtime.
func (s *SessionRouter) holdsNothing(t session.KernelTarget) bool {
	return t.EnvironmentID == nil && s.reg.Loaded() && s.reg.def == nil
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

// ConfirmAbsent has the environments of the targets read their kernels, as Observe asks them,
// within Options.ConfirmTimeout. A kernel whose environment did not read it is left out. It
// fails when a call failed and no environment answered.
func (s *SessionRouter) ConfirmAbsent(ctx context.Context, targets []session.KernelTarget) ([]session.KernelAbsence, error) {
	groups := make(map[string]*group[session.KernelAbsence], len(targets))
	var order []*group[session.KernelAbsence]
	for _, t := range targets {
		g := groupFor(groups, &order, t.EnvironmentID)
		g.names = append(g.names, t.Name)
	}
	ctx, cancel := s.reg.confirming(ctx)
	defer cancel()
	return observeGroups(ctx, s.reg, order, func(e *entry, names []string) ([]session.KernelAbsence, error) {
		return e.env.Kernels().ConfirmAbsent(ctx, names)
	})
}

// ObserveHealth asks the environments of the targets, as Observe does, for the health of their
// kernels. A kernel with no report is not unhealthy: it has no health check, the runtime does not
// know it or its environment cannot answer. It fails when a call failed and no environment
// answered.
func (s *SessionRouter) ObserveHealth(ctx context.Context, targets []session.KernelTarget) ([]session.KernelHealthReport, error) {
	groups := make(map[string]*group[session.KernelHealthReport], len(targets))
	var order []*group[session.KernelHealthReport]
	for _, t := range targets {
		g := groupFor(groups, &order, t.EnvironmentID)
		g.names = append(g.names, t.Name)
	}
	return observeGroups(ctx, s.reg, order, func(e *entry, names []string) ([]session.KernelHealthReport, error) {
		return e.env.Kernels().ObserveHealth(ctx, names)
	})
}

// NetworkRouter is the network Runtime of the worker. A network is made in every execution
// environment, so each call goes to every registered environment, and to the default runtime when
// there is one. An environment with no runtime (unavailable, or failed to build) is not asked for
// a create, and a purge waits for it. Build it with NewNetworkRouter.
type NetworkRouter struct {
	reg *Registry
}

// NewNetworkRouter returns the router on reg.
func NewNetworkRouter(reg *Registry) *NetworkRouter { return &NetworkRouter{reg: reg} }

// Loaded reports whether the registered environments were read at least once.
func (n *NetworkRouter) Loaded() bool { return n.reg.Loaded() }

// ErrNoEnvironment is the error of a create of a network in a worker that has built no
// environment and has no default runtime. The create is tried again and fails with the create
// timeout when the worker stays so.
var ErrNoEnvironment = errors.New("no execution environment is built in this worker and there is no default runtime, so the network waits and fails with the create timeout")

// Apply applies a network that is not ready yet to every environment, in parallel and within the
// call limit of each. An environment that fails is logged and the others are still asked; the
// call fails when one did, and the next call asks every environment again. A rejection of one
// environment is the reply.
func (n *NetworkRouter) Apply(ctx context.Context, r network.Request) (network.Reply, error) {
	if !n.reg.loaded.Load() {
		return network.Reply{}, ErrNotLoaded
	}
	entries := n.reg.all()
	if !slices.ContainsFunc(entries, (*entry).built) {
		return network.Reply{}, ErrNoEnvironment
	}
	calls := fanOut(ctx, entries, func(e *entry) (network.Reply, bool, error) {
		if !e.built() {
			return network.Reply{}, false, nil
		}
		var reply network.Reply
		err := e.do(ctx, func() error {
			var callErr error
			reply, callErr = e.env.Networks().Apply(ctx, r)
			return callErr
		})
		return reply, true, err
	})
	var errs []error
	for _, c := range calls {
		switch {
		case c.err != nil:
			errs = append(errs, fmt.Errorf("execution environment %s: %w", c.e.label(), c.err))
		case c.out.Rejected:
			return c.out, nil
		}
	}
	return network.Reply{}, errors.Join(errs...)
}

// Reapply applies a ready network again to each environment that can answer, in parallel. An
// environment that cannot answer is left alone, and a worker with none to ask succeeds. A
// rejection of one environment is the reply.
func (n *NetworkRouter) Reapply(ctx context.Context, r network.Request) (network.Reply, error) {
	if !n.reg.loaded.Load() {
		return network.Reply{}, ErrNotLoaded
	}
	calls := fanOut(ctx, n.reg.all(), func(e *entry) (network.Reply, bool, error) {
		if !n.reg.answers(ctx, e) {
			return network.Reply{}, false, nil
		}
		var reply network.Reply
		err := e.do(ctx, func() error {
			var err error
			reply, err = e.env.Networks().Apply(ctx, r)
			return err
		})
		return reply, true, err
	})
	var errs []error
	for _, c := range calls {
		switch {
		case c.err != nil:
			errs = append(errs, fmt.Errorf("execution environment %s: %w", c.e.label(), c.err))
		case c.out.Rejected:
			return c.out, nil
		}
	}
	return network.Reply{}, errors.Join(errs...)
}

// Delete deletes the network in every environment. A registered environment that is not
// built (unavailable or failed to build) fails the call, so the purge waits for it: the operator
// fixes or removes the environment.
func (n *NetworkRouter) Delete(ctx context.Context, t network.Target) error {
	if !n.reg.loaded.Load() {
		return ErrNotLoaded
	}
	calls := fanOut(ctx, n.reg.all(), func(e *entry) (struct{}, bool, error) {
		if !e.built() {
			return struct{}{}, false, fmt.Errorf("the environment is not built (%s), so the purge waits", e.unbuilt)
		}
		return struct{}{}, true, e.do(ctx, func() error { return e.env.Networks().Delete(ctx, t.Name) })
	})
	var errs []error
	for _, c := range calls {
		if c.err != nil {
			errs = append(errs, fmt.Errorf("execution environment %s: %w", c.e.label(), c.err))
		}
	}
	return errors.Join(errs...)
}

// Observe asks every environment for the networks of targets and returns one report for each:
// created when every environment that answered has it and at least one does (the others are left
// to the repair), absent when every environment answers absent (which is also the report with no
// environment to ask), partial when some answering one lacks it, failed when one reports it
// failed. A report of deleted or partial from one environment counts as absent there. Before the
// first load of the registered environments it returns nothing: no network is read as absent. An
// environment that cannot answer (not synced, not built, or its call failed) is left out of the
// sum: it does not block a created report, and it keeps a network from being read as absent. It
// fails when a call failed and no environment answered.
func (n *NetworkRouter) Observe(ctx context.Context, targets []network.Target) ([]network.Report, error) {
	if !n.reg.loaded.Load() {
		return nil, nil
	}
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	entries := n.reg.all()
	calls := fanOut(ctx, entries, func(e *entry) ([]network.Report, bool, error) {
		if !n.reg.answers(ctx, e) {
			return nil, false, nil
		}
		var reports []network.Report
		err := e.do(ctx, func() error {
			var callErr error
			reports, callErr = e.env.Networks().Observe(ctx, names)
			return callErr
		})
		return reports, err == nil, err
	})
	var errs []error
	answered := 0
	for _, c := range calls {
		if c.err != nil {
			errs = append(errs, fmt.Errorf("execution environment %s: %w", c.e.label(), c.err))
			slog.WarnContext(ctx, "observe the networks of the execution environment failed", "environment", c.e.label(), "error", c.err)
		}
		if c.answered {
			answered++
		}
	}
	if len(errs) > 0 && answered == 0 {
		return nil, errors.Join(errs...)
	}
	return sumNetworkReports(names, calls), nil
}

// sumNetworkReports sums the per environment reports of each name up.
func sumNetworkReports(names []string, calls []*call[[]network.Report]) []network.Report {
	out := make([]network.Report, 0, len(names))
	for _, name := range names {
		var created, absent, failed, unanswered int
		var sum network.Report
		for _, c := range calls {
			if !c.answered {
				unanswered++
				continue
			}
			i := slices.IndexFunc(c.out, func(r network.Report) bool { return r.Name == name })
			if i < 0 {
				unanswered++
				continue
			}
			switch r := c.out[i]; r.State {
			case network.ObservedAbsent, network.ObservedDeleted, network.ObservedPartial:
				absent++
			case network.ObservedFailed:
				failed++
				sum = r
			case network.ObservedCreated:
				created++
				if sum.Options == nil {
					sum.Options = r.Options
				}
			}
		}
		sum.Name = name
		switch {
		case failed > 0:
			sum.State = network.ObservedFailed
		case len(calls) == 0:
			sum.State = network.ObservedAbsent
		case absent > 0 && created+unanswered == 0:
			sum.State = network.ObservedAbsent
		case absent > 0:
			sum.State = network.ObservedPartial
		case created > 0:
			sum.State = network.ObservedCreated
		default:
			continue
		}
		out = append(out, sum)
	}
	return out
}

// call is the result of one environment in a fan out.
type call[T any] struct {
	e        *entry
	out      T
	answered bool
	err      error
}

// fanOut runs fn on every entry in parallel. fn returns whether the environment answered.
func fanOut[T any](ctx context.Context, entries []*entry, fn func(*entry) (T, bool, error)) []*call[T] {
	calls := make([]*call[T], len(entries))
	g, _ := routine.NewGroup(ctx)
	for i, e := range entries {
		calls[i] = &call[T]{e: e}
		g.Go(&fanJob[T]{c: calls[i], fn: fn})
	}
	if err := g.Wait(); err != nil {
		slog.WarnContext(ctx, "a call to an execution environment ended abnormally", "error", err)
	}
	return calls
}

// fanJob runs one call. Its failure is kept in the call, not returned, so the other
// environments are unaffected.
type fanJob[T any] struct {
	c  *call[T]
	fn func(*entry) (T, bool, error)
}

func (j *fanJob[T]) Name() string { return "call execution environment" }

func (j *fanJob[T]) Run(context.Context) error {
	j.c.out, j.c.answered, j.c.err = j.fn(j.c.e)
	return nil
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
	if !reg.loaded.Load() {
		return nil, nil
	}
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
	case !j.reg.answers(ctx, e):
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

// AppAddressRouter is the app address runtime of the worker: it sends each call to the runtime
// of the environment of the deployment, the default one for a nil environment. An environment
// that is not registered is an error to retry. Build it with NewAppAddressRouter.
type AppAddressRouter struct {
	reg *Registry
}

// NewAppAddressRouter returns the router on reg.
func NewAppAddressRouter(reg *Registry) *AppAddressRouter { return &AppAddressRouter{reg: reg} }

func (a *AppAddressRouter) on(ctx context.Context, env *entity.ExecutionEnvironmentID, call func(Environment) error) error {
	e, err := a.reg.target(env)
	if err != nil {
		return err
	}
	return e.do(ctx, func() error { return call(e.env) })
}

// Synced reports whether the routes of the environment env can be observed. It is true for one
// that cannot be asked at all, whose calls give the error.
func (a *AppAddressRouter) Synced(env *entity.ExecutionEnvironmentID) bool {
	e, err := a.reg.target(env)
	return err != nil || synced(e.env)
}

// ApplyEndpoint applies the endpoint in the environment env.
func (a *AppAddressRouter) ApplyEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, endpoint appaddress.Endpoint) (appaddress.Reply, error) {
	var reply appaddress.Reply
	err := a.on(ctx, env, func(e Environment) error {
		var callErr error
		reply, callErr = e.Addresses().ApplyEndpoint(ctx, endpoint)
		return callErr
	})
	return reply, err
}

// ApplyRoute applies the route in the environment env.
func (a *AppAddressRouter) ApplyRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, route appaddress.Route) (appaddress.Reply, error) {
	var reply appaddress.Reply
	err := a.on(ctx, env, func(e Environment) error {
		var callErr error
		reply, callErr = e.Addresses().ApplyRoute(ctx, route)
		return callErr
	})
	return reply, err
}

// ObserveRoutes returns the reports of the routes in the environment env.
func (a *AppAddressRouter) ObserveRoutes(ctx context.Context, env *entity.ExecutionEnvironmentID, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	var reports []appaddress.RouteReport
	err := a.on(ctx, env, func(e Environment) error {
		var callErr error
		reports, callErr = e.Addresses().ObserveRoutes(ctx, routes)
		return callErr
	})
	return reports, err
}

// LabelReplica labels the replica in the environment env.
func (a *AppAddressRouter) LabelReplica(ctx context.Context, env *entity.ExecutionEnvironmentID, replica appaddress.Replica) (appaddress.Reply, error) {
	var reply appaddress.Reply
	err := a.on(ctx, env, func(e Environment) error {
		var callErr error
		reply, callErr = e.AppAddresses().LabelReplica(ctx, replica)
		return callErr
	})
	return reply, err
}

// DeleteRoute deletes the route of the key in the environment env. A nil env in a worker with no
// default runtime has no route, so there is nothing to delete.
func (a *AppAddressRouter) DeleteRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error {
	if env == nil && a.reg.Loaded() && a.reg.def == nil {
		return nil
	}
	return a.on(ctx, env, func(e Environment) error { return e.Addresses().DeleteRoute(ctx, route) })
}

// DeleteEndpoint deletes the endpoint of the target in the environment env. A nil env in a worker
// with no default runtime has none, as with DeleteRoute.
func (a *AppAddressRouter) DeleteEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, target appaddress.EndpointTarget) error {
	if env == nil && a.reg.Loaded() && a.reg.def == nil {
		return nil
	}
	return a.on(ctx, env, func(e Environment) error { return e.Addresses().DeleteEndpoint(ctx, target) })
}
