package metricroutesjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// Name is the lease of the job.
const Name = "node_metric_routes"

const (
	defaultInterval    = 30 * time.Second
	defaultCallTimeout = 10 * time.Second
	defaultNamespace   = "bai-logs"
	defaultDaemonSet   = "otel-collector"
	defaultSecret      = "otel-collector-metrics-routes"
	defaultExporter    = "prometheus_remote_write"
)

// fileKey is the key of the Secret the DaemonSet reads the file of.
const fileKey = "config.yaml"

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 30s.
	Interval time.Duration
	// CallTimeout limits the write of one cluster. Default 10s.
	CallTimeout time.Duration
	// Namespace, DaemonSet and Secret name the Collector. Default bai-logs, otel-collector and
	// otel-collector-metrics-routes.
	Namespace, DaemonSet, Secret string
	// Exporter is the exporter of the install, prometheus_remote_write by default.
	Exporter string
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.CallTimeout < 0 {
		return Options{}, fmt.Errorf("metric routes options must not be negative: %+v", o)
	}
	o.Interval = orDefault(o.Interval, defaultInterval)
	o.CallTimeout = orDefault(o.CallTimeout, defaultCallTimeout)
	o.Namespace = orDefault(o.Namespace, defaultNamespace)
	o.DaemonSet = orDefault(o.DaemonSet, defaultDaemonSet)
	o.Secret = orDefault(o.Secret, defaultSecret)
	o.Exporter = orDefault(o.Exporter, defaultExporter)
	return o, nil
}

func orDefault[T string | time.Duration](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// Store is what the job reads; `store/worker/datasource` implements it.
type Store interface {
	Default(ctx context.Context, signal datasource.Signal) (datasource.Connection, bool, error)
	NodeLinks(ctx context.Context, environment entity.ExecutionEnvironmentID, signal datasource.Signal) ([]datasource.NodeLink, error)
}

// Runtimes finds the runtimes of the execution environments; `environment.Registry` implements it.
type Runtimes interface {
	Loaded() bool
	IDs() []entity.ExecutionEnvironmentID
	Lookup(id entity.ExecutionEnvironmentID) (environment.Registered, bool)
}

// Writers reads where a Collector sends the metrics of a data source, false when it names no
// address; `datasourceplugin.RemoteWrites` implements it.
type Writers interface {
	RemoteWrite(conn datasource.Connection) (datasource.RemoteWrite, bool, error)
}

// Deps are what the job is built from.
type Deps struct {
	Store    Store
	Runtimes Runtimes
	Writers  Writers
	Clock    reconcile.Clock
}

// Job keeps the routes of the metrics. Build it with New. One Run or Once runs at a time.
type Job struct {
	deps Deps
	opts Options
	// reported is what was last logged of each execution environment.
	reported map[entity.ExecutionEnvironmentID]string
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Runtimes == nil || deps.Writers == nil || deps.Clock == nil {
		return nil, errors.New("metric routes job: store, runtimes, writers and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts, reported: map[entity.ExecutionEnvironmentID]string{}}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "node metric routes" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "keep the routes of the node metrics failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.deps.Clock.After(j.opts.Interval):
		}
	}
}

// Once makes one pass. It does nothing before the execution environments are read.
func (j *Job) Once(ctx context.Context) error {
	if !j.deps.Runtimes.Loaded() {
		return nil
	}
	var fallback *Target
	conn, found, err := j.deps.Store.Default(ctx, datasource.SignalMetric)
	if err != nil {
		return err
	}
	if found {
		if fallback, err = j.target(conn); err != nil {
			return err
		}
	}
	// The first environment of each API address, empty for the cluster of the worker. IDs returns
	// the ids in order.
	clusters := map[string]entity.ExecutionEnvironmentID{}
	for _, id := range j.deps.Runtimes.IDs() {
		registered, ok := j.deps.Runtimes.Lookup(id)
		if !ok || registered.Registration.Kind != executionenvironment.KindKubernetes {
			continue
		}
		runtime, ok := registered.Env.(environment.CollectorRuntime)
		if !ok {
			continue
		}
		address := ""
		if a := registered.Registration.APIAddress; a != nil {
			address = *a
		}
		if first, taken := clusters[address]; taken {
			j.skip(ctx, id, registered.Registration.Name, first)
			continue
		}
		clusters[address] = id
		p := pass{id: id, name: registered.Registration.Name, runtime: runtime, fallback: fallback}
		if err := j.keep(ctx, p); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "keep the routes of the node metrics failed", "environment", p.name, "error", err)
		}
	}
	return nil
}

// target is the data source of conn, nil when it names no address to send to.
func (j *Job) target(conn datasource.Connection) (*Target, error) {
	write, ok, err := j.deps.Writers.RemoteWrite(conn)
	if err != nil || !ok {
		return nil, err
	}
	return &Target{ID: conn.ID.String(), RemoteWrite: write}, nil
}

// pass is one execution environment during a pass.
type pass struct {
	id       entity.ExecutionEnvironmentID
	name     string
	runtime  environment.CollectorRuntime
	fallback *Target
}

// keep writes the file of one execution environment.
func (j *Job) keep(ctx context.Context, p pass) error {
	links, err := j.deps.Store.NodeLinks(ctx, p.id, datasource.SignalMetric)
	if err != nil {
		return err
	}
	plan := Plan{Default: p.fallback, Nodes: map[string]Target{}}
	var unsent []string
	for _, l := range links {
		target, err := j.target(l.Source)
		switch {
		case err != nil:
			return err
		case target == nil:
			unsent = append(unsent, l.Node)
		case p.fallback == nil || p.fallback.ID != target.ID:
			plan.Nodes[l.Node] = *target
		}
	}
	content, err := Render(plan, j.opts.Exporter)
	if err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	written, err := p.runtime.ApplyCollectorFile(limited, datasource.CollectorFile{
		Namespace: j.opts.Namespace, DaemonSet: j.opts.DaemonSet, Secret: j.opts.Secret, Key: fileKey, Content: content,
	})
	if err != nil {
		return err
	}
	if written.Secret || written.Restart {
		slog.InfoContext(ctx, "wrote the routes of the node metrics", "environment", p.name,
			"secret", written.Secret, "restart", written.Restart, "nodes", len(plan.Nodes))
	}
	j.report(ctx, p, written.Unavailable, unsent)
	return nil
}

// skip logs once that the environment shares the cluster of first, whose file is kept alone.
func (j *Job) skip(ctx context.Context, id entity.ExecutionEnvironmentID, name string, first entity.ExecutionEnvironmentID) {
	state := "the cluster of " + first.String()
	if j.reported[id] == state {
		return
	}
	j.reported[id] = state
	slog.WarnContext(ctx, "another execution environment has the same cluster, its nodes get no route of their own",
		"environment", name, "cluster_of", first)
}

// report logs why an environment takes no file and the nodes whose data source takes none, when
// either changed.
func (j *Job) report(ctx context.Context, p pass, unavailable string, unsent []string) {
	slices.Sort(unsent)
	state := unavailable + "\n" + strings.Join(unsent, ",")
	if j.reported[p.id] == state {
		return
	}
	j.reported[p.id] = state
	if unavailable != "" {
		slog.WarnContext(ctx, "the Collector of the execution environment takes no routes", "environment", p.name, "reason", unavailable)
	}
	if len(unsent) > 0 {
		slog.WarnContext(ctx, "the data source of nodes has no remote_write_url, they send to the default one",
			"environment", p.name, "nodes", unsent)
	}
}
