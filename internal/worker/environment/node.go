package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
}

// Validate checks the options.
func (o NodeOptions) Validate() error {
	if o.Interval <= 0 {
		return fmt.Errorf("node report interval must be positive: %s", o.Interval)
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
	w := &watch{}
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
	env Environment
	g   *routine.Group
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
// interval, with the watch still running. The node of an applied report is labelled with the ids
// of its agent and resource group; a label that fails is logged and tried again at the next one.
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
	defer func() { j.labelFailures = failures }()
	for _, r := range reports {
		if !strings.HasPrefix(r.Name, prefix) {
			slog.WarnContext(ctx, "a node is not named after its execution environment", "environment", reg.Name, "node", r.Name)
			continue
		}
		r.ResourceGroup = ""
		last, failed := j.labelFailures[r.Name]
		if failed {
			failures[r.Name] = last
		}
		res, err := j.n.reporter.ReportFromEnvironment(ctx, write, r)
		if err != nil {
			slog.WarnContext(ctx, "report the node failed", "environment", reg.Name, "node", r.Name, "lease_term", j.lease.Term, "error", err)
			continue
		}
		if !res.Applied {
			continue
		}
		if err := env.LabelNode(ctx, res.AgentID, res.ResourceGroupID); err != nil {
			if !failed || last != err.Error() {
				slog.WarnContext(ctx, "label the node failed", "environment", reg.Name, "node", r.Name, "error", err)
			}
			failures[r.Name] = err.Error()
			continue
		}
		delete(failures, r.Name)
	}
	return nil
}

// environmentOfLease returns the environment a lease name names.
func environmentOfLease(name string) (entity.ExecutionEnvironmentID, error) {
	return executionenvironment.ParseLeaseName(name)
}
