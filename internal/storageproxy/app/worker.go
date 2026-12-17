package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/storageproxy/executor"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

const (
	defaultConcurrency       = 4
	defaultScanInterval      = time.Second
	defaultHeartbeatInterval = 5 * time.Second
	defaultCleanupInterval   = 10 * time.Minute
	defaultRetention         = 48 * time.Hour
	minInterval              = 10 * time.Millisecond
)

// VolumeOptions is a volume of the worker and the backend that runs its operations.
type VolumeOptions struct {
	volume.Location
	// Backend is the name of the volume backend. Empty and "vfs" are the plain directory tree.
	Backend string
}

// WorkerOptions are the settings of the Storage Proxy worker. Complete fills the defaults and
// checks them.
type WorkerOptions struct {
	StorageProxyID uuid.UUID
	Volumes        []VolumeOptions
	// Keys are the worker keys of every accepted version. The highest version signs the states.
	Keys []storageproxy.Key
	// Files are the limits of a request file.
	Files storageproxy.Options
	// DataGID is the group of every vfolder directory.
	DataGID int
	// ExpectedUID is the uid the worker must run as. A negative value does not check it.
	ExpectedUID int
	// APIUID is the uid that must own a request file. A negative value does not check it.
	APIUID int
	// APIGID is the group of the `requests/` directory. A negative value leaves it.
	APIGID int
	// Concurrency is how many requests run at once, over every volume. Zero means 4.
	Concurrency int
	// ScanInterval is the time between two scans of `requests/`. Zero means 1s.
	ScanInterval time.Duration
	// HeartbeatInterval is the time between two updates of the heartbeat file. Zero means 5s.
	HeartbeatInterval time.Duration
	// CleanupInterval is the time between two deletions of the expired files. Zero means 10m.
	CleanupInterval time.Duration
	// Retention is how long a finished request and its state file stay. Zero means 48h.
	Retention time.Duration
	// ShutdownTimeout is how long a running operation may go on after the stop. Zero means 30s.
	ShutdownTimeout time.Duration
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
	// Log is the logger. Nil means slog.Default.
	Log *slog.Logger
}

// Complete fills the defaults and checks the options.
func (o WorkerOptions) Complete() (WorkerOptions, error) {
	if o.Concurrency < 0 {
		return o, fmt.Errorf("concurrency must not be negative: %d", o.Concurrency)
	}
	if o.Concurrency == 0 {
		o.Concurrency = defaultConcurrency
	}
	for _, p := range []struct {
		name string
		v    *time.Duration
		def  time.Duration
	}{
		{"scan interval", &o.ScanInterval, defaultScanInterval},
		{"heartbeat interval", &o.HeartbeatInterval, defaultHeartbeatInterval},
		{"cleanup interval", &o.CleanupInterval, defaultCleanupInterval},
		{"shutdown timeout", &o.ShutdownTimeout, defaultShutdownTimeout},
	} {
		if *p.v == 0 {
			*p.v = p.def
		}
		if *p.v < minInterval {
			return o, fmt.Errorf("%s must be at least %s: %s", p.name, minInterval, *p.v)
		}
	}
	if o.Retention == 0 {
		o.Retention = defaultRetention
	}
	if o.DataGID < 0 {
		return o, fmt.Errorf("data gid must not be negative: %d", o.DataGID)
	}
	if len(o.Volumes) == 0 {
		return o, fmt.Errorf("no volume")
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o, nil
}

// Worker is the Storage Proxy worker: an Executor for each volume and the routines that drive them.
type Worker struct {
	execs       []*executor.Executor
	backends    []volume.Backend
	concurrency int
	scan        time.Duration
	heartbeat   time.Duration
	cleanup     time.Duration
	log         *slog.Logger
}

// NewWorker opens the volumes and creates their management directories. It fails when the process
// does not run as the expected uid.
func NewWorker(o WorkerOptions) (*Worker, error) {
	o, err := o.Complete()
	if err != nil {
		return nil, err
	}
	if o.ExpectedUID >= 0 && os.Geteuid() != o.ExpectedUID {
		return nil, fmt.Errorf("the worker runs as uid %d, not the configured %d", os.Geteuid(), o.ExpectedUID)
	}
	w := &Worker{
		concurrency: o.Concurrency, scan: o.ScanInterval, heartbeat: o.HeartbeatInterval,
		cleanup: o.CleanupInterval, log: o.Log,
	}
	ok := false
	defer func() {
		if !ok {
			_ = w.Close()
		}
	}()
	for _, v := range o.Volumes {
		b, err := newBackend(v, o)
		if err != nil {
			return nil, err
		}
		w.backends = append(w.backends, b)
		e, err := executor.New(executor.Options{
			StorageProxyID: o.StorageProxyID, Volume: v.Location, Backend: b, Keys: o.Keys, Files: o.Files,
			APIUID: o.APIUID, APIGID: o.APIGID, Retention: o.Retention, ShutdownTimeout: o.ShutdownTimeout,
			Now: o.Now, Log: o.Log,
		})
		if err == nil {
			err = e.Init()
		}
		if err != nil {
			return nil, fmt.Errorf("volume %q: %w", v.Name, err)
		}
		w.execs = append(w.execs, e)
	}
	ok = true
	return w, nil
}

func newBackend(v VolumeOptions, o WorkerOptions) (volume.Backend, error) {
	switch v.Backend {
	case "", BackendVFS:
		return volume.NewVFS(volume.VFSOptions{Name: v.Name, Root: v.Root, DataGID: o.DataGID, Now: o.Now})
	}
	return nil, fmt.Errorf("volume %q: unknown backend %q", v.Name, v.Backend)
}

// Close releases the volumes. Run calls it when it ends.
func (w *Worker) Close() (err error) {
	for _, b := range w.backends {
		defer func() {
			if cerr := b.Close(); cerr != nil && err == nil {
				err = cerr
			}
		}()
	}
	return nil
}

// Pass does one turn of every loop in order: the heartbeat, the scan with the runs of what it finds,
// and the cleanup. Run does the same on its timers and at its concurrency.
func (w *Worker) Pass(ctx context.Context) error {
	if err := eachExec(w.execs, (*executor.Executor).Heartbeat); err != nil {
		return err
	}
	for _, e := range w.execs {
		if err := e.RunOnce(ctx); err != nil {
			return err
		}
	}
	return eachExec(w.execs, (*executor.Executor).Cleanup)
}

// Executors returns the Executor of each volume, in the order of the options.
func (w *Worker) Executors() []*executor.Executor { return w.execs }

// task is a job of one volume.
type task struct {
	exec *executor.Executor
	job  executor.Job
}

// Run works until ctx ends: it scans, runs, writes the heartbeat and cleans up. It returns the
// first error of a routine.
func (w *Worker) Run(ctx context.Context) error {
	defer func() { _ = w.Close() }()
	g, _ := routine.NewGroup(ctx)
	tasks := make(chan task)
	for _, e := range w.execs {
		g.Go(scanner{exec: e, tasks: tasks, interval: w.scan, log: w.log})
		g.Go(ticker{name: "heartbeat", interval: w.heartbeat, log: w.log, work: e.Heartbeat})
		g.Go(ticker{name: "cleanup", interval: w.cleanup, log: w.log, work: e.Cleanup})
	}
	for range w.concurrency {
		g.Go(runner{tasks: tasks})
	}
	return g.Wait()
}

func eachExec(execs []*executor.Executor, f func(*executor.Executor) error) error {
	var first error
	for _, e := range execs {
		if err := f(e); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// scanner lists the requests of one volume and hands them to the runners. A volume that hangs
// holds its own scanner and nothing else.
type scanner struct {
	exec     *executor.Executor
	tasks    chan<- task
	interval time.Duration
	log      *slog.Logger
}

func (scanner) Name() string { return "storage-proxy-scanner" }

func (s scanner) Run(ctx context.Context) error {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		jobs, err := s.exec.Scan()
		if err != nil {
			s.log.Error("storage proxy worker: scan failed", "error", err)
		}
		for _, j := range jobs {
			select {
			case s.tasks <- task{exec: s.exec, job: j}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// runner runs the jobs one by one.
type runner struct {
	tasks <-chan task
}

func (runner) Name() string { return "storage-proxy-runner" }

func (r runner) Run(ctx context.Context) error {
	for {
		select {
		case t := <-r.tasks:
			t.exec.Run(ctx, t.job)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// ticker calls work now and then every interval, and logs its error.
type ticker struct {
	name     string
	interval time.Duration
	log      *slog.Logger
	work     func() error
}

func (t ticker) Name() string { return "storage-proxy-" + t.name }

func (t ticker) Run(ctx context.Context) error {
	tick := time.NewTicker(t.interval)
	defer tick.Stop()
	for {
		if err := t.work(); err != nil {
			t.log.Error("storage proxy worker: "+t.name+" failed", "error", err)
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
