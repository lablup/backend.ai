package environment

import (
	"context"
	"errors"
	"fmt"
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
	return &nodeJob{n: n, lease: l, versions: map[string]string{}}
}

// nodeJob reports the nodes of the environment of its lease until its context ends.
type nodeJob struct {
	n     *NodeReport
	lease worker.Lease
	// versions is the resourceVersion this job stored for each agent, which its next write expects.
	versions map[string]string
}

func (j *nodeJob) Name() string { return "node report " + j.lease.Name }

// Run reports the nodes at once and every interval. It returns the error of a failed read or
// write: the lease is held by another holder or lost, or the environment cannot be read, and
// the lease routine starts the job again while it holds the lease.
func (j *nodeJob) Run(ctx context.Context) error {
	id, err := environmentOfLease(j.lease.Name)
	if err != nil {
		return err
	}
	for {
		if err := j.report(ctx, id); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.n.clock.After(j.n.opts.Interval):
		}
	}
}

func (j *nodeJob) report(ctx context.Context, id entity.ExecutionEnvironmentID) error {
	found, ok := j.n.reg.Lookup(id)
	reg, env := found.Registration, found.Env
	if !ok {
		return fmt.Errorf("the execution environment %s is not registered in this worker", id)
	}
	reports, err := env.Nodes(ctx)
	if err != nil {
		return fmt.Errorf("read the nodes of the execution environment %s: %w", reg.Name, err)
	}
	prefix := executionenvironment.ClusterAgentName(reg.Name, "")
	for _, r := range reports {
		if !strings.HasPrefix(r.Name, prefix) {
			return fmt.Errorf("the node %q of the execution environment %s is not named %s<node>", r.Name, reg.Name, prefix)
		}
		if r.ResourceGroup == "" {
			r.ResourceGroup = reg.ResourceGroupName
		}
		w := agent.EnvironmentWrite{Environment: id, Lease: j.lease}
		if v, ok := j.versions[r.Name]; ok {
			w.Expected = &v
		}
		res, err := j.n.reporter.ReportFromEnvironment(ctx, w, r)
		if err != nil {
			return fmt.Errorf("report the node %s: %w", r.Name, err)
		}
		switch {
		case !res.Applied:
		case r.ResourceVersion != "":
			j.versions[r.Name] = r.ResourceVersion
		default:
			delete(j.versions, r.Name)
		}
	}
	return nil
}

// environmentOfLease returns the environment a lease name names.
func environmentOfLease(name string) (entity.ExecutionEnvironmentID, error) {
	return executionenvironment.ParseLeaseName(name)
}
