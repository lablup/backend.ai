package volumeusagejob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name names the routine.
const Name = "volume_usage"

// Store keeps the computations and the usages of the volumes (`store/worker/volumeusage`).
type Store interface {
	// Targets returns one ready volume of each of names that has one, with the computation that has
	// not ended.
	Targets(ctx context.Context, names []string) ([]storagevolume.UsageTarget, error)
	// Begin records operationID as the computation of the volume, unless it has one.
	Begin(ctx context.Context, volume entity.StorageVolumeID, operationID string) (bool, error)
	// End forgets the computation operationID of the volume.
	End(ctx context.Context, volume entity.StorageVolumeID, operationID string) error
	// Save stores the usages computed by the computation of target and ends it.
	Save(ctx context.Context, target storagevolume.UsageTarget, usages storagevolume.ScopeUsages) error
}

// Proxy is the Storage Proxies as the job uses them (`worker/storageproxyclient`).
type Proxy interface {
	// Volumes returns the names of the volumes the Storage Proxies serve.
	Volumes() []string
	// RefreshUsage requests the computation of the usage of the volume.
	RefreshUsage(ctx context.Context, volume, operationID string) (vfolder.Status, error)
	// ListOperations returns what the Storage Proxies say of the operations of queries.
	ListOperations(ctx context.Context, queries []vfolder.OperationQuery) ([]vfolder.Listing, error)
	// ReadUsage reads and verifies the usage of the volume.
	ReadUsage(ctx context.Context, volume string) (storagevolume.UsageRead, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two requests of a volume. Zero means 5m; it is 1s to 24h.
	Interval time.Duration
	// PollInterval is the time between two asks about a computation that has not ended. Zero means
	// 10s; it is 100ms to 1h.
	PollInterval time.Duration
}

const (
	defaultInterval     = 5 * time.Minute
	minInterval         = time.Second
	maxInterval         = 24 * time.Hour
	defaultPollInterval = 10 * time.Second
	minPollInterval     = 100 * time.Millisecond
	maxPollInterval     = time.Hour
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	if o.PollInterval == 0 {
		o.PollInterval = defaultPollInterval
	}
	switch {
	case o.Interval < minInterval || o.Interval > maxInterval:
		return Options{}, fmt.Errorf("volume usage interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.PollInterval < minPollInterval || o.PollInterval > maxPollInterval:
		return Options{}, fmt.Errorf("volume usage poll interval must be %s to %s: %s", minPollInterval, maxPollInterval, o.PollInterval)
	}
	return o, nil
}

// Job computes the usage of the volumes. Build it with New.
type Job struct {
	store Store
	proxy Proxy
	opts  Options
	clock reconcile.Clock

	// requested is when this server last requested a computation of each volume.
	requested map[entity.StorageVolumeID]time.Time
	// failing holds the volumes that failed last, so a failure that goes on is logged once.
	failing map[entity.StorageVolumeID]bool
}

// New returns a Job. opts is checked with Options.Complete.
func New(store Store, proxy Proxy, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil || proxy == nil:
		return nil, errors.New("volume usage job: store and proxy are required")
	case clock == nil:
		return nil, errors.New("volume usage job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, proxy: proxy, opts: opts, clock: clock, requested: map[entity.StorageVolumeID]time.Time{}, failing: map[entity.StorageVolumeID]bool{}}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run makes a pass at once and then every Options.PollInterval, or Options.Interval when that is
// shorter, until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	wait := min(j.opts.Interval, j.opts.PollInterval)
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "computing the usage of the volumes failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(wait):
		}
	}
}

// Once makes one pass. The error is the volumes that could not be listed; a failure of one volume
// is logged and does not stop the others.
func (j *Job) Once(ctx context.Context) error {
	targets, err := j.store.Targets(ctx, j.proxy.Volumes())
	if err != nil {
		return err
	}
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		j.report(ctx, t, j.visit(ctx, t))
	}
	return nil
}

// report logs a volume that starts to fail, and each failure at debug.
func (j *Job) report(ctx context.Context, t storagevolume.UsageTarget, err error) {
	if err == nil {
		delete(j.failing, t.ID)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if !j.failing[t.ID] {
		j.failing[t.ID] = true
		slog.WarnContext(ctx, "the usage of a volume could not be computed", "volume", t.Name, "error", err)
		return
	}
	slog.DebugContext(ctx, "the usage of a volume could not be computed", "volume", t.Name, "error", err)
}

// visit ends the computation of the volume when it is over and requests the next one when it is due.
func (j *Job) visit(ctx context.Context, t storagevolume.UsageTarget) error {
	if t.OperationID != "" {
		ended, err := j.collect(ctx, t)
		if err != nil || !ended {
			return err
		}
	}
	return j.request(ctx, t)
}

// collect asks about the computation of the volume. It reports whether the computation ended.
func (j *Job) collect(ctx context.Context, t storagevolume.UsageTarget) (bool, error) {
	listed, err := j.proxy.ListOperations(ctx, []vfolder.OperationQuery{{ID: t.OperationID, Volume: t.Name}})
	if err != nil {
		return false, err
	}
	// No listing is a computation still to be waited for.
	if len(listed) == 0 {
		return false, nil
	}
	l := listed[0]
	switch {
	case l.Err != nil:
		return false, l.Err
	case l.Resend:
		return j.end(ctx, t, nil)
	}
	switch l.Status.State {
	case vfolder.ObservedRunning:
		return false, nil
	case vfolder.ObservedFailed:
		return j.end(ctx, t, fmt.Errorf("the computation %s failed: %s: %s", t.OperationID, l.Status.Code, l.Status.Message))
	case vfolder.ObservedSucceeded:
		return j.save(ctx, t)
	}
	return false, fmt.Errorf("the computation %s is in the state %q", t.OperationID, l.Status.State)
}

// save reads the usage of a succeeded computation and stores it.
func (j *Job) save(ctx context.Context, t storagevolume.UsageTarget) (bool, error) {
	read, err := j.proxy.ReadUsage(ctx, t.Name)
	if err != nil {
		return false, err
	}
	if read.Invalid != "" {
		return j.end(ctx, t, errors.New(read.Invalid))
	}
	if err := j.store.Save(ctx, t, read.Usages); err != nil {
		return false, err
	}
	return true, nil
}

// end ends the computation of the volume and returns cause, the failure that ended it, if any.
func (j *Job) end(ctx context.Context, t storagevolume.UsageTarget, cause error) (bool, error) {
	if err := j.store.End(ctx, t.ID, t.OperationID); err != nil {
		return false, errors.Join(cause, err)
	}
	return true, cause
}

// request requests a computation of the volume when Options.Interval has passed since the last one.
func (j *Job) request(ctx context.Context, t storagevolume.UsageTarget) error {
	now := j.clock.Now()
	if last, ok := j.requested[t.ID]; ok && now.Sub(last) < j.opts.Interval {
		return nil
	}
	id := storageproxy.UsageOperationID(t.Name, now)
	if _, err := storageproxy.ParseOperationID(id); err != nil {
		return err
	}
	begun, err := j.store.Begin(ctx, t.ID, id)
	if err != nil || !begun {
		return err
	}
	j.requested[t.ID] = now
	st, err := j.proxy.RefreshUsage(ctx, t.Name, id)
	if err != nil {
		return err
	}
	if st.State == vfolder.ObservedFailed {
		t.OperationID = id
		_, err := j.end(ctx, t, fmt.Errorf("the request %s was refused: %s: %s", id, st.Code, st.Message))
		return err
	}
	return nil
}
