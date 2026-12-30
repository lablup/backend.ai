package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/reconcile"
	workerreleasedfrontend "github.com/lablup/backend.ai/internal/store/worker/releasedfrontend"
	"github.com/lablup/backend.ai/internal/worker/environment"
	releasedfrontendjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedfrontend"
)

// registerReleasedFrontends registers the routine that closes the addresses of the releasing
// ingress frontends.
func registerReleasedFrontends(w *reconcile.Worker, pool *pgxpool.Pool, runtimes *environment.Registry, o releasedfrontendjob.Options) error {
	store, err := workerreleasedfrontend.New(pool)
	if err != nil {
		return err
	}
	job, err := releasedfrontendjob.New(releasedfrontendjob.Deps{
		Store: store, Routes: environment.NewAppAddressRouter(runtimes), Runtimes: runtimes, Clock: reconcile.SystemClock{},
	}, o)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(releasedfrontendjob.Name, job)
}
