package app

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/worker/environment"
	metricroutesjob "github.com/lablup/backend.ai/internal/worker/periodic/metricroutes"
)

// metricRoutesDeps are what the job of the routes of the node metrics is built from.
type metricRoutesDeps struct {
	pool     *pgxpool.Pool
	secrets  *secret.Pool
	runtimes *environment.Registry
	opts     metricroutesjob.Options
}

// registerMetricRoutes registers the job that keeps the routes of the node metrics in the
// Collectors of the clusters.
func registerMetricRoutes(w *reconcile.Worker, d metricRoutesDeps) error {
	sources, err := newDataSources(dataSourceDeps{pool: d.pool, secrets: d.secrets})
	if err != nil {
		return err
	}
	writers, err := datasourceplugin.NewRemoteWrites(sources.plugins)
	if err != nil {
		return err
	}
	job, err := metricroutesjob.New(metricroutesjob.Deps{
		Store: sources.store, Runtimes: d.runtimes, Writers: writers, Clock: reconcile.SystemClock{},
	}, d.opts)
	if err != nil {
		return err
	}
	return w.RegisterRoutine(metricroutesjob.Name, job)
}
