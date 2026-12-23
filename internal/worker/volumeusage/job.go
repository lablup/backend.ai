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
	// Save stores the usages computed by the computation of target and ends it. It reports false
	// when it stored none, the usages being no newer than the stored ones.
	Save(ctx context.Context, target storagevolume.UsageTarget, usages storagevolume.ScopeUsages) (bool, error)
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
	// LastAnswer returns the Storage Proxy that serves the volume, and false when the last call to
	// it got no answer.
	LastAnswer(volume string) (string, bool)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two requests of a volume. Zero means 5m; it is 1s to 24h.
	Interval time.Duration
	// PollInterval is the time between two asks about a computation that has not ended. Zero means
	// 10s; it is 100ms to 1h.
	PollInterval time.Duration
	// ClockSkew is how far ahead of the clock of the server the time of a computation may be. A
	// result further ahead is not stored, so a Storage Proxy whose clock jumped forward does not
	// keep later results out. Zero means 1m; it is 1s to 1h.
	ClockSkew time.Duration
}

const (
	defaultInterval     = 5 * time.Minute
	minInterval         = time.Second
	maxInterval         = 24 * time.Hour
	defaultPollInterval = 10 * time.Second
	minPollInterval     = 100 * time.Millisecond
	maxPollInterval     = time.Hour
	defaultClockSkew    = time.Minute
	minClockSkew        = time.Second
	maxClockSkew        = time.Hour
)

// The causes of a warning that have no error code of the Storage Proxy.
const (
	causeError     = ""
	causeInvalid   = "invalid_usage"
	causeFuture    = "computed_in_the_future"
	causeNotStored = "not_stored"
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	if o.PollInterval == 0 {
		o.PollInterval = defaultPollInterval
	}
	if o.ClockSkew == 0 {
		o.ClockSkew = defaultClockSkew
	}
	switch {
	case o.ClockSkew < minClockSkew || o.ClockSkew > maxClockSkew:
		return Options{}, fmt.Errorf("volume usage clock skew must be %s to %s: %s", minClockSkew, maxClockSkew, o.ClockSkew)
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
	// failing is the cause last warned about of each volume with no stored computation since, so
	// a cause that goes on is logged once.
	failing map[entity.StorageVolumeID]string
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
	return &Job{store: store, proxy: proxy, opts: opts, clock: clock, requested: map[entity.StorageVolumeID]time.Time{}, failing: map[entity.StorageVolumeID]string{}}, nil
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

// Once makes one pass: it asks about every computation that has not ended in one call, then ends
// and requests the computations of each volume. The volumes of a Storage Proxy that gave no
// answer are left for the next pass. The error is the volumes or the computations that could not
// be listed; a failure of one volume is logged and does not stop the others.
func (j *Job) Once(ctx context.Context) error {
	targets, err := j.store.Targets(ctx, j.proxy.Volumes())
	if err != nil {
		return err
	}
	var queries []vfolder.OperationQuery
	for _, t := range targets {
		if t.OperationID != "" {
			queries = append(queries, vfolder.OperationQuery{ID: t.OperationID, Volume: t.Name})
		}
	}
	listed := map[string]vfolder.Listing{}
	if len(queries) > 0 {
		out, err := j.proxy.ListOperations(ctx, queries)
		if err != nil {
			return err
		}
		for _, l := range out {
			listed[l.ID] = l
		}
	}
	// silent holds the Storage Proxies that gave no answer in this pass.
	silent := map[string]bool{}
	for _, t := range targets {
		if l, ok := listed[t.OperationID]; ok && l.Err != nil {
			j.failed(ctx, t, l.Err, silent)
		}
	}
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if proxy, _ := j.proxy.LastAnswer(t.Name); silent[proxy] {
			continue
		}
		var l *vfolder.Listing
		if found, ok := listed[t.OperationID]; ok {
			l = &found
		}
		if err := j.visit(ctx, t, l); err != nil {
			j.failed(ctx, t, err, silent)
		}
	}
	return nil
}

// failed warns about the failure of the volume, and adds its Storage Proxy to silent when the
// Storage Proxy did not answer.
func (j *Job) failed(ctx context.Context, t storagevolume.UsageTarget, err error, silent map[string]bool) {
	if proxy, answered := j.proxy.LastAnswer(t.Name); !answered {
		silent[proxy] = true
	}
	j.warn(ctx, t, causeError, err)
}

// warn logs the cause for the volume once, and at debug while it goes on.
func (j *Job) warn(ctx context.Context, t storagevolume.UsageTarget, cause string, err error) {
	if ctx.Err() != nil {
		return
	}
	level := slog.LevelDebug
	if last, ok := j.failing[t.ID]; !ok || last != cause {
		j.failing[t.ID] = cause
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, "the usage of a volume could not be computed", "volume", t.Name, "error", err)
}

// visit ends the computation of the volume when it is over and requests the next one when it is
// due. l is what the Storage Proxy says of the computation, nil when it says nothing: the
// computation is then still to be waited for.
func (j *Job) visit(ctx context.Context, t storagevolume.UsageTarget, l *vfolder.Listing) error {
	if t.OperationID != "" {
		if l == nil || l.Err != nil {
			return nil
		}
		ended, err := j.collect(ctx, t, *l)
		if err != nil || !ended {
			return err
		}
	}
	return j.request(ctx, t)
}

// collect acts on what the Storage Proxy says of the computation of the volume. It reports whether
// the computation ended.
func (j *Job) collect(ctx context.Context, t storagevolume.UsageTarget, l vfolder.Listing) (bool, error) {
	if l.Resend {
		return j.resend(ctx, t, l.Status)
	}
	switch l.Status.State {
	case vfolder.ObservedRunning:
		return false, nil
	case vfolder.ObservedFailed:
		j.warn(ctx, t, l.Status.Code, fmt.Errorf("the computation %s failed: %s: %s", t.OperationID, l.Status.Code, l.Status.Message))
		return j.end(ctx, t)
	case vfolder.ObservedSucceeded:
		return j.save(ctx, t)
	}
	return false, fmt.Errorf("the computation %s is in the state %q", t.OperationID, l.Status.State)
}

// resend requests the computation of the volume again under its operation id, so the Storage Proxy
// takes it as the same computation. A superseded one is dropped instead: every attempt of it would
// be superseded by the later request the Storage Proxy has seen. status is the failed state that
// asks for it, zero when there is none.
func (j *Job) resend(ctx context.Context, t storagevolume.UsageTarget, status vfolder.Status) (bool, error) {
	if status.Code != "" {
		j.warn(ctx, t, status.Code, fmt.Errorf("the computation %s failed and is requested again: %s: %s", t.OperationID, status.Code, status.Message))
	}
	if status.Code == storageproxy.CodeSuperseded {
		return j.end(ctx, t)
	}
	return false, j.send(ctx, t)
}

// save reads the usage of a succeeded computation and stores it.
func (j *Job) save(ctx context.Context, t storagevolume.UsageTarget) (bool, error) {
	read, err := j.proxy.ReadUsage(ctx, t.Name)
	if err != nil {
		return false, err
	}
	if read.Invalid != "" {
		j.warn(ctx, t, causeInvalid, errors.New(read.Invalid))
		return j.end(ctx, t)
	}
	if at := read.Usages.ComputedAt; at.After(j.clock.Now().Add(j.opts.ClockSkew)) {
		j.warn(ctx, t, causeFuture, fmt.Errorf("the usage is not stored: it was computed at %s, ahead of the clock of this server", at.UTC().Format(time.RFC3339)))
		return j.end(ctx, t)
	}
	stored, err := j.store.Save(ctx, t, read.Usages)
	if err != nil {
		return false, err
	}
	if stored {
		delete(j.failing, t.ID)
	} else {
		j.warn(ctx, t, causeNotStored, fmt.Errorf("the usage is not stored: it was computed at %s, no later than the stored one", read.Usages.ComputedAt.UTC().Format(time.RFC3339)))
	}
	return true, nil
}

// end ends the computation of the volume.
func (j *Job) end(ctx context.Context, t storagevolume.UsageTarget) (bool, error) {
	if err := j.store.End(ctx, t.ID, t.OperationID); err != nil {
		return false, err
	}
	return true, nil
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
	t.OperationID = id
	return j.send(ctx, t)
}

// send requests the computation of the volume recorded in t, and ends it when the request is
// refused for good.
func (j *Job) send(ctx context.Context, t storagevolume.UsageTarget) error {
	st, err := j.proxy.RefreshUsage(ctx, t.Name, t.OperationID)
	if err != nil {
		return err
	}
	if st.State == vfolder.ObservedFailed {
		j.warn(ctx, t, st.Code, fmt.Errorf("the request %s was refused: %s: %s", t.OperationID, st.Code, st.Message))
		_, err := j.end(ctx, t)
		return err
	}
	return nil
}
