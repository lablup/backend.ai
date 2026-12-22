package app

import (
	"context"
	"fmt"
	"log/slog"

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
}

func newDataSources(pool *pgxpool.Pool, secrets *secret.Pool, bootstrap *datasource.Bootstrap) (dataSources, error) {
	store, err := workerdatasource.New(pool, secrets)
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
	return dataSources{store: store, metrics: metrics, bootstrap: bootstrap}, nil
}

// ensureDefaults creates the data source of -metric-store-url when the metrics have no default one.
func (d dataSources) ensureDefaults(ctx context.Context) error {
	if d.bootstrap == nil {
		return nil
	}
	created, err := d.store.EnsureDefault(ctx, *d.bootstrap)
	if err != nil {
		return fmt.Errorf("create the default metric data source: %w", err)
	}
	if created {
		slog.InfoContext(ctx, "created the default metric data source", "name", d.bootstrap.Name)
	}
	return nil
}
