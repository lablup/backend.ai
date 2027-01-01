package app

import (
	"context"
	"log/slog"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	datasourcevictorialogs "github.com/lablup/backend.ai/internal/datasourceplugin/victorialogs"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
)

// metricSourceDeps are what ensureMetricSource takes.
type metricSourceDeps struct {
	// store is the Deps of the data source store but Kinds.
	store datasourcestore.Deps
	// bootstrap is the data source of -metric-store-url, nil with none.
	bootstrap *datasource.Bootstrap
}

// ensureMetricSource creates the data source of -metric-store-url when the metrics have no default
// one.
func ensureMetricSource(ctx context.Context, d metricSourceDeps) error {
	if d.bootstrap == nil {
		return nil
	}
	registry, err := dataSourceRegistry()
	if err != nil {
		return err
	}
	store, err := newDataSourceStore(d.store, registry)
	if err != nil {
		return err
	}
	done, err := datasourceplugin.EnsureDefault(ctx, store, *d.bootstrap)
	if err != nil {
		return err
	}
	if !done {
		slog.WarnContext(ctx, datasourceplugin.LogNameTaken, "signal", d.bootstrap.Signal, "name", d.bootstrap.Name)
	}
	return nil
}

// dataSourceRegistry returns the registry of the built-in data source plugins.
func dataSourceRegistry() (*datasourceplugin.Registry, error) {
	registry := datasourceplugin.NewRegistry()
	prometheus, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		return nil, err
	}
	if err := datasourceplugin.Register(registry, prometheus); err != nil {
		return nil, err
	}
	victorialogs, err := datasourcevictorialogs.NewProvider(datasourcevictorialogs.Options{})
	if err != nil {
		return nil, err
	}
	if err := datasourceplugin.Register(registry, victorialogs); err != nil {
		return nil, err
	}
	return registry, nil
}

// newDataSourceStore builds the data source store of d with the checks of registry.
func newDataSourceStore(d datasourcestore.Deps, registry *datasourceplugin.Registry) (*datasourcestore.Store, error) {
	kinds, err := datasourceplugin.NewKinds(registry)
	if err != nil {
		return nil, err
	}
	d.Kinds = kinds
	return datasourcestore.New(d)
}
