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
	// the signal `metric` returns a MetricSource, one of the
	// signal `log` a LogSource.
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
	// Query runs q under its limits. Its errors are those of domain/metric.
	Query(ctx context.Context, q metric.Query) (metric.Result, error)
	// LabelValues returns the values of a label under the conditions and limits of q. Its errors
	// are those of domain/metric.
	LabelValues(ctx context.Context, q metric.ValuesQuery) ([]string, error)
}

// RemoteWriter is implemented by the Source of a data source a Collector can send metrics to.
type RemoteWriter interface {
	// RemoteWrite returns where to send, and false when the data source names no address.
	RemoteWrite() (datasource.RemoteWrite, bool)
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
