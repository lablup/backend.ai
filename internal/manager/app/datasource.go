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
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
)

// defaultMetricsDeps are what defaultMetrics takes.
type defaultMetricsDeps struct {
	pool    *pgxpool.Pool
	secrets *secret.Pool
	// bootstrap is the data source of -metric-store-url, nil with none.
	bootstrap *datasource.Bootstrap
}

// defaultMetrics creates the data source of -metric-store-url when the metrics have no default one
// and returns the queries of the default one.
func defaultMetrics(ctx context.Context, d defaultMetricsDeps) (*datasourceplugin.DefaultMetrics, error) {
	store, err := datasourcestore.New(d.pool, d.secrets)
	if err != nil {
		return nil, err
	}
	registry := datasourceplugin.NewRegistry()
	prometheus, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		return nil, err
	}
	if err := datasourceplugin.Register(registry, prometheus); err != nil {
		return nil, err
	}
	if d.bootstrap != nil {
		created, err := store.EnsureDefault(ctx, *d.bootstrap)
		if err != nil {
			return nil, fmt.Errorf("create the default metric data source: %w", err)
		}
		if created {
			slog.InfoContext(ctx, "created the default metric data source", "name", d.bootstrap.Name)
		}
	}
	return datasourceplugin.NewDefaultMetrics(store, registry)
}
