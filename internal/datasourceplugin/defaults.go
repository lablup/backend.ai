package datasourceplugin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// Reader reads the default data source of a signal. The data source stores implement it.
type Reader interface {
	// Default returns the default data source of signal, and false when there is none. An error
	// with true is a *datasource.SecretError: there is a default data source and its secret
	// cannot be read.
	Default(ctx context.Context, signal datasource.Signal) (datasource.Connection, bool, error)
}

// DefaultMetrics queries the default data source of the signal `metric`. Each query reads the row
// and configures its plugin. Build it with NewDefaultMetrics.
type DefaultMetrics struct {
	reader   Reader
	registry *Registry
}

// NewDefaultMetrics returns the DefaultMetrics that reads from reader the plugins of registry.
func NewDefaultMetrics(reader Reader, registry *Registry) (*DefaultMetrics, error) {
	switch {
	case reader == nil:
		return nil, errors.New("default metrics: Reader is required")
	case registry == nil:
		return nil, errors.New("default metrics: Registry is required")
	}
	return &DefaultMetrics{reader: reader, registry: registry}, nil
}

// Instant runs the query at one time.
func (m *DefaultMetrics) Instant(ctx context.Context, expr string, at time.Time) (metric.Result, error) {
	src, err := m.source(ctx)
	if err != nil {
		return metric.Result{}, err
	}
	return src.Instant(ctx, expr, at)
}

// Range runs the query over a range.
func (m *DefaultMetrics) Range(ctx context.Context, expr string, r metric.TimeRange) (metric.Result, error) {
	src, err := m.source(ctx)
	if err != nil {
		return metric.Result{}, err
	}
	return src.Range(ctx, expr, r)
}

// source configures the plugin of the default data source. No default data source, and one that
// cannot be used, answer 503.
func (m *DefaultMetrics) source(ctx context.Context) (MetricSource, error) {
	conn, found, err := m.reader.Default(ctx, datasource.SignalMetric)
	switch {
	case err != nil && found:
		return nil, metricpreset.StoreUnusable(err)
	case err != nil:
		return nil, err
	}
	if !found {
		return nil, metricpreset.StoreNotConfigured()
	}
	ext, ok := m.registry.Get(entityext.Name(conn.Kind))
	if !ok {
		return nil, metricpreset.StoreUnusable(fmt.Errorf("data source %s: the plugin %q is not registered", conn.Name, conn.Kind))
	}
	src, err := ext.Spec.Provider.Configure(Config{Settings: conn.Config, Secret: conn.Secret})
	if err != nil {
		return nil, metricpreset.StoreUnusable(fmt.Errorf("data source %s: %w", conn.Name, err))
	}
	metrics, ok := src.(MetricSource)
	if !ok {
		return nil, metricpreset.StoreUnusable(fmt.Errorf("data source %s: the plugin %q queries no metrics", conn.Name, conn.Kind))
	}
	return metrics, nil
}
