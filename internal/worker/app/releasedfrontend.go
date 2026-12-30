package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/reconcile"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	"github.com/lablup/backend.ai/internal/worker/environment"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// releasedFrontendDeps are what the routine of the released frontends is built from.
type releasedFrontendDeps struct {
	pool     *pgxpool.Pool
	runtimes *environment.Registry
	wake     workerreleasedfrontend.Waker
	opts     releasedfrontendjob.Options
}

// registerReleasedFrontends registers the routine that closes the addresses of the releasing
// ingress frontends.
func registerReleasedFrontends(w *reconcile.Worker, d releasedFrontendDeps) error {
	store, err := workerreleasedfrontend.New(d.pool, d.wake)
	if err != nil {
		return err
	}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{
		Store: store, Routes: environment.NewAppAddressRouter(d.runtimes), Runtimes: d.runtimes, Clock: reconcile.SystemClock{},
	}, d.opts)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(releasedfrontendjob.Name, job)
}
