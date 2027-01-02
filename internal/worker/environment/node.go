package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
)

// Reporter applies the report of a node an environment observed. The store implements it
// (`store/worker/agent`); it refuses the write when the lease is not held with its term.
type Reporter interface {
	ReportFromEnvironment(ctx context.Context, w agent.EnvironmentWrite, r agent.Report) (agent.ReportResult, error)
}

// NodeOptions tunes the node report.
type NodeOptions struct {
	// Interval is the time between two reports of the nodes of an environment.
	Interval time.Duration
	// LabelTimeout is the time one pass spends to label the nodes, so that a slow or refused
	// label does not delay the next report. The nodes left are labelled at the next passes.
	LabelTimeout time.Duration
	// Changes receives the change hints of the environments whose Watcher is a ChangeSource.
	// Nil passes none.
	Changes ChangeSink
}

// Validate checks the options.
func (o NodeOptions) Validate() error {
	if o.Interval <= 0 {
		return fmt.Errorf("node report interval must be positive: %s", o.Interval)
	}
	if o.LabelTimeout <= 0 {
		return fmt.Errorf("node label timeout must be positive: %s", o.LabelTimeout)
	}
	return nil
}

// NodeReport builds the job of the lease of an environment: the report of its nodes as agents.
// Build it with NewNodeReport.
type NodeReport struct {
	reg      *Registry
	reporter Reporter
	clock    reconcile.Clock
	opts     NodeOptions
}

// NewNodeReport returns the NodeReport on the registry.
func NewNodeReport(reg *Registry, reporter Reporter, clock reconcile.Clock, opts NodeOptions) (*NodeReport, error) {
	if reg == nil || reporter == nil || clock == nil {
		return nil, errors.New("node report: registry, reporter and clock are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &NodeReport{reg: reg, reporter: reporter, clock: clock, opts: opts}, nil
}

// LeaseNames returns the lease names of the registered environments, for reconcile.LeasedSet.
func (n *NodeReport) LeaseNames(context.Context) ([]string, error) {
	ids := n.reg.IDs()
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = executionenvironment.LeaseName(id)
	}
	return out, nil
}

// Job returns the job of an acquired lease. The job writes under the term of l.
func (n *NodeReport) Job(l worker.Lease) routine.Routine {
	return &nodeJob{n: n, lease: l}
}

// nodeJob reports the nodes of the environment of its lease until its context ends.
type nodeJob struct {
	n     *NodeReport
	lease worker.Lease
	// labelFailures is why the label of each node failed last, for the nodes whose label is not
	// written yet. The same reason is logged once.
	labelFailures map[string]string
	// labelNext is the node the labels of the next pass start at: where the time of the last one
	// ran out. Empty starts at the first node.
	labelNext string
}

func (j *nodeJob) Name() string { return "node report " + j.lease.Name }

// Run reports the nodes at once and every interval until ctx ends. It also runs the Routine of
// the environment when it is a Watcher, and runs it again on the environment that replaces it.
// It returns an error only when the environment is no longer registered in this worker.
func (j *nodeJob) Run(ctx context.Context) error {
	id, err := environmentOfLease(j.lease.Name)
	if err != nil {
		return err
	}
	w := &watch{id: id, changes: j.n.opts.Changes}
	defer w.stop(ctx)
	for {
		if err := j.report(ctx, id, w); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.n.clock.After(j.n.opts.Interval):
		}
	}
}

// watch runs the routine of the Watcher the job serves, one at a time.
type watch struct {
	id      entity.ExecutionEnvironmentID
	changes ChangeSink
	env     Environment
	g       *routine.Group
}

// follow runs the routine of env when it is not the one running, and stops the one of the
// environment it replaces.
func (w *watch) follow(ctx context.Context, env Environment) {
	if w.env == env {
		select {
		case <-w.g.Done():
			// The routine returned: start it again with the next interval.
		default:
			return
		}
	}
	w.stop(ctx)
	wr, ok := env.(Watcher)
	if !ok {
		return
	}
	listen(env, w.id, w.changes)
	g, _ := routine.NewGroup(ctx)
	g.Go(wr.Routine())
	w.env, w.g = env, g
}

func (w *watch) stop(ctx context.Context) {
	g := w.g
	w.env, w.g = nil, nil
	if g == nil {
		return
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.WarnContext(ctx, "the routine of an execution environment failed", "error", err)
	}
}

// report reads the nodes of the environment and writes each under the lease. A node that fails is
// logged and the others are still reported: a lost lease fails every node, and the lease routine
// stops the job. A node that is not named after the environment is left out. An environment that
// is not synced yet, and a read of the nodes that fails, are logged and tried again at the next
// interval, with the watch still running. The nodes of the applied reports are labelled after
// every node is reported (label).
func (j *nodeJob) report(ctx context.Context, id entity.ExecutionEnvironmentID, w *watch) error {
	found, ok := j.n.reg.Lookup(id)
	if !ok {
		return fmt.Errorf("the execution environment %s is not registered in this worker", id)
	}
	reg, env := found.Registration, found.Env
	w.follow(ctx, env)
	if !synced(env) {
		return nil
	}
	reports, err := env.Nodes(ctx)
	if err != nil {
		slog.WarnContext(ctx, "read the nodes of the execution environment failed", "environment", reg.Name, "error", err)
		return nil
	}
	prefix := executionenvironment.ClusterAgentName(reg.Name, "")
	write := agent.EnvironmentWrite{Environment: id, Lease: j.lease, ResourceGroup: reg.ClusterGroupID}
	// Only the failures of the nodes still listed are kept.
	failures := map[string]string{}
	var targets []labelTarget
	for _, r := range reports {
		if !strings.HasPrefix(r.Name, prefix) {
			slog.WarnContext(ctx, "a node is not named after its execution environment", "environment", reg.Name, "node", r.Name)
			continue
		}
		r.ResourceGroup = ""
		if last, failed := j.labelFailures[r.Name]; failed {
			failures[r.Name] = last
		}
		res, err := j.n.reporter.ReportFromEnvironment(ctx, write, r)
		if err != nil {
			slog.WarnContext(ctx, "report the node failed", "environment", reg.Name, "node", r.Name, "lease_term", j.lease.Term, "error", err)
			continue
		}
		if res.Applied {
			targets = append(targets, labelTarget{node: r.Name, labels: agent.NodeLabels{
				AgentID: res.AgentID, ResourceGroupID: res.ResourceGroupID, Schedulable: res.Schedulable,
			}})
		}
	}
	j.labelFailures = failures
	j.label(ctx, labelPass{environment: reg.Name, env: env, targets: targets})
	return nil
}

// labelTarget is the node of an applied report and what its labels are written from.
type labelTarget struct {
	node   string
	labels agent.NodeLabels
}

// labelPass is the labels of one report of the nodes of an environment.
type labelPass struct {
	environment string
	env         Environment
	targets     []labelTarget
}

// label writes the labels of the targets within NodeOptions.LabelTimeout, from labelNext in the
// order of the names. A label that fails is logged once for each reason and tried again at the
// next pass. When the time runs out, the next pass starts at the node it stopped at, or after it
// when that node alone took the whole time, so that every node has its turn.
func (j *nodeJob) label(ctx context.Context, p labelPass) {
	targets := p.targets
	if len(targets) == 0 {
		return
	}
	slices.SortFunc(targets, func(a, b labelTarget) int { return strings.Compare(a.node, b.node) })
	start := max(0, slices.IndexFunc(targets, func(t labelTarget) bool { return t.node >= j.labelNext }))
	j.labelNext = ""

	// The context has no deadline: the rate limiter of a client refuses a wait that passes one
	// before the context ends, which would look like a failure of the node.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	g, _ := routine.NewGroup(ctx)
	defer func() {
		g.Stop()
		if err := g.Wait(); err != nil {
			slog.WarnContext(ctx, "the timer of the node labels failed", "error", err)
		}
	}()
	g.Go(expiry{after: j.n.clock.After(j.n.opts.LabelTimeout), expire: cancel})

	for i := range targets {
		t := targets[(start+i)%len(targets)]
		err := p.env.LabelNode(ctx, t.labels)
		switch {
		case err == nil:
			delete(j.labelFailures, t.node)
		case ctx.Err() != nil:
			if i == 0 {
				t = targets[(start+1)%len(targets)]
			}
			j.labelNext = t.node
			slog.DebugContext(ctx, "the labels of the other nodes wait for the next report", "environment", p.environment, "next", t.node)
			return
		default:
			if last, failed := j.labelFailures[t.node]; !failed || last != err.Error() {
				slog.WarnContext(ctx, "label the node failed", "environment", p.environment, "node", t.node, "error", err)
			}
			j.labelFailures[t.node] = err.Error()
		}
	}
}

// expiry calls expire once after fires, unless its context ends first.
type expiry struct {
	after  <-chan time.Time
	expire context.CancelFunc
}

func (expiry) Name() string { return "node label timeout" }

func (e expiry) Run(ctx context.Context) error {
	select {
	case <-e.after:
		e.expire()
	case <-ctx.Done():
	}
	return nil
}

// environmentOfLease returns the environment a lease name names.
func environmentOfLease(name string) (entity.ExecutionEnvironmentID, error) {
	return executionenvironment.ParseLeaseName(name)
}
