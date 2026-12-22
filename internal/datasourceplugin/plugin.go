// Package datasourceplugin is the contract between core and a data source plugin (BEP-1097). Core
// keeps the `data_sources` rows, picks the data source of a query and encrypts the secret. A plugin
// handles the configuration and the protocol of one kind of store and nothing else: it has no
// database.
//
// A kind is an entity extension of the kind `data_source` (BEP-1096, Kind). Register puts a
// Provider into a Registry, and a `data_sources` row selects it by `kind`.
//
//   - Provider is one kind: Descriptor declares the signal and the `config` and `secret` shapes
//     (Registry.Validate checks a write against them), and Configure makes the Source of one row.
//   - Source is a configured data source. Every Source has Check. The Source of a `metric` plugin
//     is also a MetricSource.
//   - DefaultMetrics queries the default metric data source: it reads the row on each query, so a
//     changed address applies without a restart. A query answers in the types of domain/metric.
//   - EnsureDefault creates the default data source of the start-up.
//
// The errors of a query are those of domain/metricpreset (StoreDownError and its constructors).
// The subpackage prometheus is the plugin of a store with the Prometheus query API.
package datasourceplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Kind is the entity kind of the entity extensions of a data source.
const Kind entityext.Kind = "data_source"

// Descriptor is what core reads of a kind without configuring it.
type Descriptor struct {
	// Name is the kind, the value of `data_sources.kind` and the name in the Registry.
	Name entityext.Name
	// Signal is the signal the data sources of the kind store.
	Signal datasource.Signal
	// Settings is the shape of the `config` of a data source. Required.
	Settings entityext.Shape
	// Secret is the shape of the `secret` of a data source. Nil for a kind that takes none.
	Secret entityext.Shape
}

// Config is one `data_sources` row as a plugin gets it.
type Config struct {
	// Settings is the `config` of the row.
	Settings entityext.Settings
	// Secret is the decrypted `secret` of the row as a JSON object, nil when the row has none.
	Secret json.RawMessage
}

// Provider is one kind of data source.
type Provider interface {
	// Descriptor declares the kind. It is the same value on every call.
	Descriptor() Descriptor
	// Configure makes the Source of one row. It opens no connection: Check does. A Provider of
	// the signal `metric` returns a MetricSource.
	Configure(cfg Config) (Source, error)
}

// Source is a configured data source.
type Source interface {
	// Check tests that the store answers with this configuration. It writes nothing.
	Check(ctx context.Context) error
}

// MetricSource is the Source of a data source of the signal `metric`. A call holds no database
// connection.
type MetricSource interface {
	Source
	// Instant runs the PromQL query at one time.
	Instant(ctx context.Context, expr string, at time.Time) (metric.Result, error)
	// Range runs the PromQL query over a range.
	Range(ctx context.Context, expr string, r metric.TimeRange) (metric.Result, error)
}

// Spec is what core reads of an entity extension: the Provider.
type Spec struct {
	Provider Provider
}

// Registry is the registry of the kinds of data source.
type Registry = entityext.Registry[Spec]

// NewRegistry returns an empty Registry of Kind. app registers the built-in kinds with Register.
func NewRegistry() *Registry { return entityext.NewRegistry[Spec](Kind) }

// Register puts p in r under the name of its Descriptor.
func Register(r *Registry, p Provider) error {
	if p == nil {
		return errors.New("data source plugin: Provider is nil")
	}
	d := p.Descriptor()
	switch d.Signal {
	case datasource.SignalMetric, datasource.SignalLog:
	default:
		return fmt.Errorf("data source plugin %s: %q is not a signal", d.Name, d.Signal)
	}
	return r.Register(entityext.Extension[Spec]{Name: d.Name, Settings: d.Settings, Secret: d.Secret, Spec: Spec{Provider: p}})
}
