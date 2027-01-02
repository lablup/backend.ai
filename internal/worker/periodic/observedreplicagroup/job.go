package observedreplicagroupjob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "observed_replica_group"

const (
	defaultInterval    = 5 * time.Second
	defaultCallTimeout = 10 * time.Second
	defaultBatch       = 100
	defaultMissingWait = 30 * time.Second
	defaultEndedWindow = 24 * time.Hour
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
	// MissingWait is how long a replica is to be missing from every report before it ends.
	// Default 30s.
	MissingWait time.Duration
	// EndedWindow is how old the end of a replica with no record may be for it to be recorded:
	// an older one may have been deleted after its retention, which is a day or longer.
	// Default 24h.
	EndedWindow time.Duration
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.CallTimeout < 0 || o.Batch < 0 || o.MissingWait < 0 || o.EndedWindow < 0 {
		return Options{}, fmt.Errorf("observed replica group options must not be negative: %+v", o)
	}
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.CallTimeout = cmp.Or(o.CallTimeout, defaultCallTimeout)
	o.Batch = cmp.Or(o.Batch, defaultBatch)
	o.MissingWait = cmp.Or(o.MissingWait, defaultMissingWait)
	o.EndedWindow = cmp.Or(o.EndedWindow, defaultEndedWindow)
	return o, nil
}

// Store is what the job reads and writes; `store/worker/deployment` implements it.
type Store interface {
	ObservableGroups(ctx context.Context, after deployment.ReplicaGroupID, limit int) ([]deployment.ObservedGroup, error)
	RecordObservation(ctx context.Context, group deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) (deployment.ObservationResult, error)
}

// Groups observes replica groups; `environment.ReplicaGroupRouter` implements it.
type Groups interface {
	Observe(ctx context.Context, env entity.ExecutionEnvironmentID, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error)
	// ConfirmAbsentReplicas returns the replicas of ids the group does not have, read from the
	// environment itself and not from a cache.
	ConfirmAbsentReplicas(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID, ids []string) ([]string, error)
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
	// missing is when each replica of a group that the reports no longer have was first seen
	// missing. It is kept in memory only: after a restart or a change of the lease it is counted
	// again. Only the routine of the job reads and writes it.
	missing map[deployment.ReplicaGroupID]map[string]time.Time
	// lease is the lease the job runs under.
	lease worker.Lease
}

// Under returns a job of the same store and options that runs under lease, with nothing
// counted as missing.
func (j *Job) Under(lease worker.Lease) *Job {
	return &Job{deps: j.deps, opts: j.opts, lease: lease, missing: map[deployment.ReplicaGroupID]map[string]time.Time{}}
}

// Interval is the time between two passes.
func (j *Job) Interval() time.Duration { return j.opts.Interval }

// pass is what one pass gathers.
type pass struct {
	seen     map[deployment.ReplicaGroupID]bool
	problems map[problemKey]*problemSum
}

type problemKey struct {
	environment entity.ExecutionEnvironmentID
	cause       deployment.ObservationCause
}

// problemSum is the number of replicas with a problem and one of them.
type problemSum struct {
	replicas int
	example  deployment.ObservationProblem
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
	return &Job{deps: deps, opts: opts, missing: map[deployment.ReplicaGroupID]map[string]time.Time{}}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "observed replica groups" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	clear(j.missing)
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
	p := pass{seen: map[deployment.ReplicaGroupID]bool{}, problems: map[problemKey]*problemSum{}}
	defer p.log(ctx)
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
			p.seen[g.ID] = true
			if _, ok := byEnvironment[g.EnvironmentID]; !ok {
				environments = append(environments, g.EnvironmentID)
			}
			byEnvironment[g.EnvironmentID] = append(byEnvironment[g.EnvironmentID], g)
		}
		for _, env := range environments {
			if stalled[env] {
				continue
			}
			timedOut, err := j.observe(ctx, p, byEnvironment[env])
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
	// A group that is no longer asked about is forgotten.
	if ctx.Err() == nil {
		maps.DeleteFunc(j.missing, func(id deployment.ReplicaGroupID, _ map[string]time.Time) bool { return !p.seen[id] })
	}
	return errors.Join(failed...)
}

// observe asks one environment about its groups and records the reports. timedOut is set when
// the environment did not answer in time.
func (j *Job) observe(ctx context.Context, p pass, groups []deployment.ObservedGroup) (timedOut bool, err error) {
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
		gone, err := j.confirmGone(call, g, reports[i])
		if err != nil {
			failed = append(failed, err)
		}
		g.AbsentWait, g.EndedWindow, g.Gone = 2*j.opts.CallTimeout, j.opts.EndedWindow, gone
		g.Lease = j.lease
		result, err := j.deps.Store.RecordObservation(ctx, g, reports[i])
		if err != nil {
			failed = append(failed, err)
		}
		j.remember(g, result.Missing)
		p.add(env, result.Problems)
	}
	return false, errors.Join(failed...)
}

// confirmGone are the replicas of gone that the report does not have and the environment
// confirms it does not have: the cache a report is from may be behind. Only those replicas are
// asked about. With a failed read none is gone, and they are asked again at the next pass.
func (j *Job) confirmGone(ctx context.Context, g deployment.ObservedGroup, report replicagroup.ReplicaGroupReport) (map[string]time.Time, error) {
	gone := j.gone(g)
	for _, r := range report.Replicas {
		delete(gone, r.ID)
	}
	if len(gone) == 0 {
		return nil, nil
	}
	ids, err := j.deps.Groups.ConfirmAbsentReplicas(ctx, g.EnvironmentID, g.ID, slices.Sorted(maps.Keys(gone)))
	if err != nil {
		return nil, fmt.Errorf("confirm the missing replicas of the replica group %s: %w", g.ID, err)
	}
	out := make(map[string]time.Time, len(ids))
	for _, id := range ids {
		out[id] = gone[id]
	}
	return out, nil
}

// gone are the replicas of the group that have been missing long enough, with when each was
// first seen missing.
func (j *Job) gone(g deployment.ObservedGroup) map[string]time.Time {
	out := map[string]time.Time{}
	for id, first := range j.missing[g.ID] {
		if g.At.Sub(first) >= j.opts.MissingWait {
			out[id] = first
		}
	}
	return out
}

// remember keeps when each of the missing replicas was first seen missing; one that is not
// missing any more is forgotten.
func (j *Job) remember(g deployment.ObservedGroup, missing []string) {
	next := make(map[string]time.Time, len(missing))
	for _, id := range missing {
		first, ok := j.missing[g.ID][id]
		if !ok {
			first = g.At
		}
		next[id] = first
	}
	if len(next) == 0 {
		delete(j.missing, g.ID)
		return
	}
	j.missing[g.ID] = next
}

func (p pass) add(env entity.ExecutionEnvironmentID, problems []deployment.ObservationProblem) {
	for _, problem := range problems {
		key := problemKey{environment: env, cause: problem.Cause}
		sum, ok := p.problems[key]
		if !ok {
			sum = &problemSum{example: problem}
			p.problems[key] = sum
		}
		sum.replicas++
	}
}

// log writes one line for each environment and cause.
func (p pass) log(ctx context.Context) {
	for key, sum := range p.problems {
		slog.WarnContext(ctx, "replicas could not be recorded as reported", "execution_environment", key.environment,
			"cause", key.cause, "replicas", sum.replicas, "replica_group", sum.example.Group,
			"runtime_id", sum.example.RuntimeID, "value", sum.example.Value)
	}
}
