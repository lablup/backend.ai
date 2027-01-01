package releasedfrontendjob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the lease of the job.
const Name = "released_ingress_frontend"

const (
	defaultInterval    = 15 * time.Second
	defaultGrace       = time.Minute
	defaultCallTimeout = 10 * time.Second
	defaultBatch       = 100
)

// Options tunes the job. A zero field takes its default.
type Options struct {
	// Interval is the time between two passes. Default 15s.
	Interval time.Duration
	// Grace is how long after its release a frontend is taken. It has to be longer than a write of
	// a route may take. Default 1m.
	Grace time.Duration
	// CallTimeout limits one request to a cluster. Default 10s.
	CallTimeout time.Duration
	// Batch is the most frontends of one pass. Default 100.
	Batch int
}

// Complete fills the defaults and checks the options.
func (o Options) Complete() (Options, error) {
	if o.Interval < 0 || o.Grace < 0 || o.CallTimeout < 0 || o.Batch < 0 {
		return Options{}, fmt.Errorf("released frontend options must not be negative: %+v", o)
	}
	o.Interval = cmp.Or(o.Interval, defaultInterval)
	o.Grace = cmp.Or(o.Grace, defaultGrace)
	o.CallTimeout = cmp.Or(o.CallTimeout, defaultCallTimeout)
	o.Batch = cmp.Or(o.Batch, defaultBatch)
	return o, nil
}

// Store is what the job reads and writes; `store/worker/releasedfrontend` implements it.
type Store interface {
	Due(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.Released, error)
	Remove(ctx context.Context, id ingressid.FrontendID) error
	Defer(ctx context.Context, id ingressid.FrontendID) error
	DueGroups(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.EndedGroup, error)
	RecordGroup(ctx context.Context, group ingressfrontend.EndedGroup, deleted bool) error
	DueSessions(ctx context.Context, grace time.Duration, limit int) ([]ingressfrontend.EndedSession, error)
	RecordSession(ctx context.Context, session ingressfrontend.EndedSession, deleted bool) error
}

// Routes deletes the routes of a frontend and the endpoints of replica groups and sessions;
// `environment.AppAddressRouter` implements it. An absent one is success.
type Routes interface {
	DeleteRoute(ctx context.Context, env *entity.ExecutionEnvironmentID, route appaddress.RouteKey) error
	DeleteEndpoint(ctx context.Context, env *entity.ExecutionEnvironmentID, target appaddress.EndpointTarget) error
}

// Runtimes says whether the execution environments are read; `environment.Registry` implements it.
type Runtimes interface {
	Loaded() bool
}

// Deps are what the job is built from.
type Deps struct {
	Store    Store
	Routes   Routes
	Runtimes Runtimes
	Clock    reconcile.Clock
}

// Job closes the addresses. Build it with New.
type Job struct {
	deps Deps
	opts Options
}

// New returns a Job.
func New(deps Deps, opts Options) (*Job, error) {
	if deps.Store == nil || deps.Routes == nil || deps.Runtimes == nil || deps.Clock == nil {
		return nil, errors.New("released frontend job: store, routes, runtimes and clock are required")
	}
	opts, err := opts.Complete()
	if err != nil {
		return nil, err
	}
	return &Job{deps: deps, opts: opts}, nil
}

// Name names the routine of the job.
func (j *Job) Name() string { return "released ingress frontends" }

// Run makes a pass at once and every Options.Interval until ctx ends. It returns nil.
func (j *Job) Run(ctx context.Context) error {
	for {
		if err := j.Once(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "close the addresses of the released frontends failed", "error", err)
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
	due, err := j.deps.Store.Due(ctx, j.opts.Grace, j.opts.Batch)
	if err != nil {
		return err
	}
	stalled := map[entity.ExecutionEnvironmentID]bool{}
	for _, f := range due {
		if ctx.Err() != nil {
			return nil
		}
		env := environmentOf(f.EnvironmentID)
		if !stalled[env] {
			stalled[env] = j.remove(ctx, f)
			continue
		}
		if err := j.deps.Store.Defer(ctx, f.Frontend); err != nil {
			return err
		}
	}
	if err := j.services(ctx, stalled); err != nil {
		return err
	}
	return j.sessionServices(ctx, stalled)
}

// services deletes the app Services of the ended replica groups.
func (j *Job) services(ctx context.Context, stalled map[entity.ExecutionEnvironmentID]bool) error {
	groups, err := j.deps.Store.DueGroups(ctx, j.opts.Grace, j.opts.Batch)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil
		}
		env := environmentOf(g.EnvironmentID)
		if !stalled[env] {
			stalled[env] = j.deleteService(ctx, g)
			continue
		}
		if err := j.deps.Store.RecordGroup(ctx, g, false); err != nil {
			return err
		}
	}
	return nil
}

// deleteService deletes the app Service of one group and records the result. It reports whether
// the environment did not answer in time.
func (j *Job) deleteService(ctx context.Context, g ingressfrontend.EndedGroup) bool {
	call, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	target := appaddress.EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](g.ID)}
	err := j.deps.Routes.DeleteEndpoint(call, g.EnvironmentID, target)
	timedOut := err != nil && call.Err() != nil
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "delete the app Service of the replica group failed", "replica_group", g.ID, "error", err)
	}
	if recordErr := j.deps.Store.RecordGroup(ctx, g, err == nil); recordErr != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "record the app Service of the replica group failed", "replica_group", g.ID, "error", recordErr)
	}
	return timedOut
}

// sessionServices deletes the app Services of the ended sessions.
func (j *Job) sessionServices(ctx context.Context, stalled map[entity.ExecutionEnvironmentID]bool) error {
	sessions, err := j.deps.Store.DueSessions(ctx, j.opts.Grace, j.opts.Batch)
	if err != nil {
		return err
	}
	for _, s := range sessions {
		if ctx.Err() != nil {
			return nil
		}
		env := environmentOf(s.EnvironmentID)
		if !stalled[env] {
			stalled[env] = j.deleteSessionService(ctx, s)
			continue
		}
		if err := j.deps.Store.RecordSession(ctx, s, false); err != nil {
			return err
		}
	}
	return nil
}

// deleteSessionService is deleteService for the Service of a session.
func (j *Job) deleteSessionService(ctx context.Context, s ingressfrontend.EndedSession) bool {
	call, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	err := j.deps.Routes.DeleteEndpoint(call, s.EnvironmentID, appaddress.EndpointTarget{Session: &appaddress.SessionRun{Session: s.ID}})
	timedOut := err != nil && call.Err() != nil
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "delete the app Service of the session failed", "session", s.ID, "error", err)
	}
	if recordErr := j.deps.Store.RecordSession(ctx, s, err == nil); recordErr != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "record the app Service of the session failed", "session", s.ID, "error", recordErr)
	}
	return timedOut
}

// environmentOf is the key of an environment; the zero id is the default one.
func environmentOf(id *entity.ExecutionEnvironmentID) entity.ExecutionEnvironmentID {
	if id == nil {
		return entity.ExecutionEnvironmentID{}
	}
	return *id
}

// remove closes the address of one frontend and removes it, or defers it. It reports whether the
// environment did not answer in time.
func (j *Job) remove(ctx context.Context, f ingressfrontend.Released) bool {
	call, cancel := context.WithTimeout(ctx, j.opts.CallTimeout)
	defer cancel()
	err := j.closeRoutes(call, f)
	timedOut := err != nil && call.Err() != nil
	if err == nil {
		err = j.deps.Store.Remove(ctx, f.Frontend)
	}
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "close the address of the released frontend failed", "ingress_frontend", f.Frontend, "error", err)
		if err := j.deps.Store.Defer(ctx, f.Frontend); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "defer the released frontend failed", "ingress_frontend", f.Frontend, "error", err)
		}
	}
	return timedOut
}

// closeRoutes deletes the route of the previous address of the frontend and then the one of the
// current address.
func (j *Job) closeRoutes(ctx context.Context, f ingressfrontend.Released) error {
	for _, previous := range []bool{true, false} {
		if err := j.deps.Routes.DeleteRoute(ctx, f.EnvironmentID, appaddress.RouteKey{Frontend: f.Frontend, Previous: previous}); err != nil {
			return err
		}
	}
	return nil
}
