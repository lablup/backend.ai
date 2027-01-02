package releasedreplicagroupjob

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
const Name = "released_replica_group"

const (
	defaultInterval    = 15 * time.Second
	defaultCallTimeout = 10 * time.Second
	defaultBatch       = 100
)

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 15s.
	Interval time.Duration
	// CallTimeout limits the requests of one group. It is at least the one of the apply, whose
	// double the confirmation waits for. Default 10s.
	CallTimeout time.Duration
	// Batch is the most groups of one pass. Default 100.
	Batch int
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.CallTimeout < 0 || o.Batch < 0 {
		return Options{}, fmt.Errorf("released replica group options must not be negative: %+v", o)
	}
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.CallTimeout = cmp.Or(o.CallTimeout, defaultCallTimeout)
	o.Batch = cmp.Or(o.Batch, defaultBatch)
	return o, nil
}

// Store is what the job reads and writes; `store/worker/deployment` implements it.
type Store interface {
	DueGroupDeletions(ctx context.Context, wait time.Duration, limit int) ([]deployment.DueGroupDeletion, error)
	GroupDeletionDue(ctx context.Context, d deployment.DueGroupDeletion) (bool, error)
	RecordGroupDeletion(ctx context.Context, d deployment.DueGroupDeletion, result deployment.GroupDeletionResult) error
}

// Groups deletes and observes replica groups; `environment.ReplicaGroupRouter` implements it.
type Groups interface {
	Delete(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID) error
	Observe(ctx context.Context, env entity.ExecutionEnvironmentID, groups []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error)
	// ConfirmAbsentGroup reports whether the environment has nothing of the group, read from the
	// environment itself: the report of Observe may come from a cache that is behind.
	ConfirmAbsentGroup(ctx context.Context, env entity.ExecutionEnvironmentID, group replicagroup.ReplicaGroupID) (bool, error)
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

// Job deletes the ended replica groups. Build it with New.
type Job struct {
	deps Deps
	opts Options
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Groups == nil || deps.Runtimes == nil || deps.Clock == nil {
		return nil, errors.New("released replica group job: store, groups, runtimes and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "released replica groups" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "delete the ended replica groups failed", "error", err)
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
	due, err := j.deps.Store.DueGroupDeletions(ctx, 2*j.opts.CallTimeout, j.opts.Batch)
	if err != nil {
		return err
	}
	stalled := map[entity.ExecutionEnvironmentID]bool{}
	for _, d := range due {
		if ctx.Err() != nil {
			return nil
		}
		result := deployment.GroupDeletionSkipped
		if !stalled[d.EnvironmentID] {
			// The calls before this one took time: the group may be in use again.
			still, err := j.deps.Store.GroupDeletionDue(ctx, d)
			if err != nil {
				return err
			}
			if !still {
				continue
			}
			result, stalled[d.EnvironmentID] = j.delete(ctx, d)
		}
		if err := j.deps.Store.RecordGroupDeletion(ctx, d, result); err != nil {
			return err
		}
	}
	return nil
}

// delete deletes one group. stalled is set when the environment did not answer in time or the
// read that confirms the absence failed, which the router may end before the time of the call.
func (j *Job) delete(ctx context.Context, d deployment.DueGroupDeletion) (result deployment.GroupDeletionResult, stalled bool) {
	call, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	err := j.deps.Groups.Delete(call, d.EnvironmentID, d.ID)
	var reports []replicagroup.ReplicaGroupReport
	if err == nil && d.Confirm {
		reports, err = j.deps.Groups.Observe(call, d.EnvironmentID, []replicagroup.ReplicaGroupID{d.ID})
	}
	gone, unread := false, false
	if err == nil && slices.ContainsFunc(reports, func(r replicagroup.ReplicaGroupReport) bool { return r.Group == d.ID && r.Absent }) {
		gone, err = j.deps.Groups.ConfirmAbsentGroup(call, d.EnvironmentID, d.ID)
		unread = err != nil
	}
	if err != nil {
		slog.WarnContext(ctx, "delete the replica group failed", "replica_group", d.ID, "error", err)
		return deployment.GroupDeletionFailed, unread || call.Err() != nil
	}
	if gone {
		return deployment.GroupDeletionGone, false
	}
	return deployment.GroupDeletionAsked, false
}
