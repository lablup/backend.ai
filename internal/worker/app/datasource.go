package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/secret"
	workerdatasource "github.com/lablup/backend.ai/internal/store/worker/datasource"
)

// dataSources are the data sources of the worker: the queries of the default metric data source and
// the creation of the one of -metric-store-url.
type dataSources struct {
	store   *workerdatasource.Store
	metrics *datasourceplugin.DefaultMetrics
	// bootstrap is the data source of -metric-store-url, nil with none.
	bootstrap *datasource.Bootstrap
	// retry is the gap between two attempts of the routine.
	retry time.Duration
}

// dataSourceDeps are what newDataSources takes.
type dataSourceDeps struct {
	pool      *pgxpool.Pool
	secrets   *secret.Pool
	bootstrap *datasource.Bootstrap
	retry     time.Duration
}

func newDataSources(d dataSourceDeps) (dataSources, error) {
	store, err := workerdatasource.New(d.pool, d.secrets)
	if err != nil {
		return dataSources{}, err
	}
	registry := datasourceplugin.NewRegistry()
	prometheus, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{Timeout: metricQueryTimeout})
	if err != nil {
		return dataSources{}, err
	}
	if err := datasourceplugin.Register(registry, prometheus); err != nil {
		return dataSources{}, err
	}
	metrics, err := datasourceplugin.NewDefaultMetrics(store, registry)
	if err != nil {
		return dataSources{}, err
	}
	return dataSources{store: store, metrics: metrics, bootstrap: d.bootstrap, retry: d.retry}, nil
}

// Name implements routine.Routine.
func (dataSources) Name() string { return "default data source" }

// Run creates the data source of -metric-store-url when the metrics have no default one, and with
// no address warns when there is none. A failure does not stop the worker: it is logged and tried
// again every retry, until the metrics have a default data source.
func (d dataSources) Run(ctx context.Context) error {
	for {
		done, err := d.ensure(ctx)
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "the default metric data source was not checked or created, trying again", "retry", d.retry, "error", err)
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d.retry):
		}
	}
}

// ensure reports whether there is nothing left to do.
func (d dataSources) ensure(ctx context.Context) (bool, error) {
	if d.bootstrap != nil {
		return datasourceplugin.EnsureDefault(ctx, d.store, *d.bootstrap)
	}
	_, found, err := d.store.Default(ctx, datasource.SignalMetric)
	if err != nil && !found {
		return false, err
	}
	if !found {
		slog.WarnContext(ctx, "metric store is not configured: the auto scaling rules of the deployments fail until -metric-store-url is set")
	}
	return true, nil
}
