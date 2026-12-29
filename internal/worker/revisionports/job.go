package revisionportsjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "revision_ports"

// Store reads and fills the revisions.
type Store interface {
	// Portless returns at most limit model revisions with no port whose id is after after.
	Portless(ctx context.Context, after deployment.RevisionID, limit int) ([]deployment.PortlessRevision, error)
	// Fill writes what the revision serves, unless it has ports. It reports whether it wrote.
	Fill(ctx context.Context, id deployment.RevisionID, serving deployment.Serving) (bool, error)
}

// Files reads the files of the model vfolders through their Storage Proxies.
type Files interface {
	// Serves reports whether a Storage Proxy serves the volume.
	Serves(volume string) bool
	// ReadFile reads the file at path of the vfolder. The error is a Storage Proxy that cannot
	// serve the request at all.
	ReadFile(ctx context.Context, folder vfolder.Folder, path string) (vfolder.FileContent, error)
}

// Options tune the job. Complete fills the defaults and checks them.
type Options struct {
	// Interval is the time between two passes. Zero means 10m; it is 1m to 24h.
	Interval time.Duration
	// Batch is the number of revisions read at a time. Zero means 100; it is 1 to 1000.
	Batch int
	// FileReads is the most reads of a model definition file in one pass. Zero means 100; it is
	// 2 to 1000, since a revision that names no path reads up to two names.
	FileReads int
}

const (
	defaultInterval  = 10 * time.Minute
	minInterval      = time.Minute
	maxInterval      = 24 * time.Hour
	defaultBatch     = 100
	maxBatch         = 1000
	defaultFileReads = 100
	minFileReads     = 2
	maxFileReads     = 1000
)

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval == 0 {
		o.Interval = defaultInterval
	}
	if o.Batch == 0 {
		o.Batch = defaultBatch
	}
	if o.FileReads == 0 {
		o.FileReads = defaultFileReads
	}
	switch {
	case o.Interval < minInterval || o.Interval > maxInterval:
		return Options{}, fmt.Errorf("revision ports interval must be %s to %s: %s", minInterval, maxInterval, o.Interval)
	case o.Batch < 1 || o.Batch > maxBatch:
		return Options{}, fmt.Errorf("revision ports batch must be 1 to %d: %d", maxBatch, o.Batch)
	case o.FileReads < minFileReads || o.FileReads > maxFileReads:
		return Options{}, fmt.Errorf("revision ports file reads must be %d to %d: %d", minFileReads, maxFileReads, o.FileReads)
	}
	return o, nil
}

// Job fills the ports of the revisions. Build it with New.
type Job struct {
	store Store
	files Files
	opts  Options
	clock reconcile.Clock

	// failed holds the revisions whose file cannot fill them, so it is read less and less often.
	failed map[deployment.RevisionID]failure
	// resume is the last revision whose file was read by a pass that used up its reads, so the
	// next pass reads the ones after it first. Zero starts at the first.
	resume deployment.RevisionID
}

// New returns a Job. files is nil when no Storage Proxy is configured: no file is read then.
// opts is checked with Options.Complete.
func New(store Store, files Files, opts Options, clock reconcile.Clock) (*Job, error) {
	switch {
	case store == nil:
		return nil, errors.New("revision ports job: store is required")
	case clock == nil:
		return nil, errors.New("revision ports job: clock is required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{store: store, files: files, opts: opts, clock: clock, failed: map[deployment.RevisionID]failure{}}, nil
}

// Name names the routine.
func (j *Job) Name() string { return Name }

// Run fills at once and then every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil {
			slog.ErrorContext(ctx, "filling the ports of the revisions failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-j.clock.After(j.opts.Interval):
		}
	}
}

// Once runs one pass. It returns the revisions that could not be read or written, joined; a
// failed revision does not stop the pass.
func (j *Job) Once(ctx context.Context) error {
	var after deployment.RevisionID
	var errs []error
	invalid := 0
	files := newFilePass(j.opts.FileReads)
	defer func() {
		if invalid > 0 {
			slog.WarnContext(ctx, "model revisions have a model definition that is not valid", "count", invalid)
		}
		files.report(ctx)
	}()
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		revisions, err := j.store.Portless(ctx, after, j.opts.Batch)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		for _, r := range revisions {
			after = r.ID
			if r.NeedsFile() {
				if err := j.visit(ctx, files, r); err != nil {
					errs = append(errs, err)
				}
				continue
			}
			serving, ok, err := j.serving(r)
			switch {
			case err != nil:
				invalid++
				slog.DebugContext(ctx, "the model definition of a revision is not valid", "revision", r.ID.UUID(), "error", err)
			case ok:
				if err := j.fill(ctx, r.ID, serving); err != nil {
					errs = append(errs, err)
				}
			}
		}
		if len(revisions) < j.opts.Batch {
			errs = append(errs, j.finish(ctx, files)...)
			return errors.Join(errs...)
		}
	}
}

// serving reads what the revision serves; ok is false for one the database has no port for.
func (j *Job) serving(r deployment.PortlessRevision) (serving deployment.Serving, ok bool, err error) {
	layers, ok := r.Layers()
	if !ok {
		return deployment.Serving{}, false, nil
	}
	serving, err = r.Serve(layers)
	return serving, len(serving.Ports) > 0, err
}

// fill writes what the revision serves and logs a revision written without its command.
func (j *Job) fill(ctx context.Context, id deployment.RevisionID, serving deployment.Serving) error {
	filled, err := j.store.Fill(ctx, id, serving)
	if filled && serving.Refused != nil {
		slog.WarnContext(ctx, "a revision is filled with its ports alone: no command and no preset value", "revision", id.UUID(), "error", serving.Refused)
	}
	return err
}
