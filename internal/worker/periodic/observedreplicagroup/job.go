package observedreplicagroupjob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "observed_replica_group"

const (
	defaultInterval    = 5 * time.Second
	defaultCallTimeout = 10 * time.Second
	defaultBatch       = 100
)

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 5s.
	Interval time.Duration
	// CallTimeout limits one question to an environment. An absent group is not believed until
	// twice it passed since an apply. Default 10s.
	CallTimeout time.Duration
	// Batch is the most groups of one question. Default 100.
	Batch int
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.CallTimeout < 0 || o.Batch < 0 {
		return Options{}, fmt.Errorf("observed replica group options must not be negative: %+v", o)
	}
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.CallTimeout = cmp.Or(o.CallTimeout, defaultCallTimeout)
	o.Batch = cmp.Or(o.Batch, defaultBatch)
	return o, nil
}

// Store is what the job reads and writes; `store/worker/deployment` implements it.
type Store interface {
	ObservableGroups(ctx context.Context, after deployment.ReplicaGroupID, limit int) ([]deployment.ObservedGroup, error)
	RecordObservation(ctx context.Context, group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) error
}

// Groups observes replica groups; `environment.ReplicaGroupRouter` implements it.
type Groups interface {
	Observe(ctx context.Context, env entity.ExecutionEnvironmentID, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error)
}

// Runtimes says whether the execution environments are read; `environment.Registry` implements it.
type Runtimes interface {
	Loaded() bool
}

// Deps are what the job is built from.
type Deps struct {
	Store    Store
	Groups   Groups
	Runtimes Runtimes
	Clock    reconcile.Clock
}

// Job records the replicas of the replica groups. Build it with New.
type Job struct {
	deps Deps
	opts Options
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Groups == nil || deps.Runtimes == nil || deps.Clock == nil {
		return nil, errors.New("observed replica group job: store, groups, runtimes and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "observed replica groups" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "observe the replica groups failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.deps.Clock.After(j.opts.Interval):
		}
	}
}

// Once makes one pass over every group. It does nothing before the execution environments are
// read. An environment that did not answer in time is not asked again in the pass.
func (j *Job) Once(ctx context.Context) error {
	if !j.deps.Runtimes.Loaded() {
		return nil
	}
	stalled := map[entity.ExecutionEnvironmentID]bool{}
	var after deployment.ReplicaGroupID
	var failed []error
	for ctx.Err() == nil {
		groups, err := j.deps.Store.ObservableGroups(ctx, after, j.opts.Batch)
		if err != nil {
			return errors.Join(append(failed, err)...)
		}
		byEnvironment := map[entity.ExecutionEnvironmentID][]deployment.ObservedGroup{}
		var environments []entity.ExecutionEnvironmentID
		for _, g := range groups {
			if _, ok := byEnvironment[g.EnvironmentID]; !ok {
				environments = append(environments, g.EnvironmentID)
			}
			byEnvironment[g.EnvironmentID] = append(byEnvironment[g.EnvironmentID], g)
		}
		for _, env := range environments {
			if stalled[env] {
				continue
			}
			timedOut, err := j.observe(ctx, byEnvironment[env])
			stalled[env] = timedOut
			if err != nil {
				failed = append(failed, err)
			}
		}
		if len(groups) < j.opts.Batch {
			break
		}
		after = groups[len(groups)-1].ID
	}
	return errors.Join(failed...)
}

// observe asks one environment about its groups and records the reports. timedOut is set when
// the environment did not answer in time.
func (j *Job) observe(ctx context.Context, groups []deployment.ObservedGroup) (timedOut bool, err error) {
	env := groups[0].EnvironmentID
	ids := make([]replicagroup.ReplicaGroupID, 0, len(groups))
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	call, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	reports, err := j.deps.Groups.Observe(call, env, ids)
	if err != nil {
		slog.WarnContext(ctx, "observe the replica groups failed", "execution_environment", env, "error", err)
		return call.Err() != nil, nil
	}
	var failed []error
	for _, g := range groups {
		i := slices.IndexFunc(reports, func(r replicagroup.ReplicaGroupReport) bool { return r.Group == g.ID })
		if i < 0 {
			continue
		}
		g.AbsentWait = 2 * j.opts.CallTimeout
		if err := j.deps.Store.RecordObservation(ctx, g, reports[i]); err != nil {
			failed = append(failed, err)
		}
	}
	return false, errors.Join(failed...)
}
