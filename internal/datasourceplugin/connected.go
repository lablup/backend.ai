package datasourceplugin

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

// Metrics queries a metric data source a caller chose. Build it with NewMetrics.
type Metrics struct {
	registry *Registry
}

// NewMetrics returns the Metrics of the plugins of registry.
func NewMetrics(registry *Registry) (*Metrics, error) {
	if registry == nil {
		return nil, errors.New("metrics: Registry is required")
	}
	return &Metrics{registry: registry}, nil
}

// Query runs q on the data source of conn. One no plugin can query answers metric.NoStore.
func (m *Metrics) Query(ctx context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error) {
	ext, ok := m.registry.Get(entityext.Name(conn.Kind))
	if !ok {
		return metric.Result{}, metric.NoStore(fmt.Errorf("data source %s: the plugin %q is not registered", conn.Name, conn.Kind))
	}
	src, err := ext.Spec.Provider.Configure(Config{Settings: conn.Config, Secret: conn.Secret})
	if err != nil {
		return metric.Result{}, metric.NoStore(fmt.Errorf("data source %s: %w", conn.Name, err))
	}
	metrics, ok := src.(MetricSource)
	if !ok {
		return metric.Result{}, metric.NoStore(fmt.Errorf("data source %s: the plugin %q queries no metrics", conn.Name, conn.Kind))
	}
	return metrics.Query(ctx, q)
}
