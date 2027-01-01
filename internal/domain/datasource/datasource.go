package datasource

import (
	"encoding/json"
	"fmt"
	"log/slog"

	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Signal is what a data source stores, the value of `data_sources.signal`.
type Signal string

// The signals.
const (
	SignalMetric Signal = "metric"
	SignalLog    Signal = "log"
)

// Connection is what a data source plugin is configured with: a `data_sources` row with its
// secret decrypted.
type Connection struct {
	ID   datasourceentity.DataSourceID
	Name string
	// Kind is the name of the data source plugin.
	Kind string
	// Config holds the values of the row that are not secret.
	Config entityext.Settings
	// Secret is the decrypted `secret` JSON object, nil for none. Do not log it.
	Secret json.RawMessage
}

// String is the connection without its secret and its config. A Connection prints, encodes and
// logs as this.
func (c Connection) String() string {
	return fmt.Sprintf("connection(%s, %s, %s, hidden)", c.ID.UUID(), c.Name, c.Kind)
}

// GoString is String for %#v.
func (c Connection) GoString() string { return c.String() }

// Format is String for every verb.
func (c Connection) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(c.String())) }

// MarshalJSON encodes String.
func (c Connection) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

// LogValue is String for slog.
func (c Connection) LogValue() slog.Value { return slog.StringValue(c.String()) }

// Source is the data source of a decided query, read in the transaction of the decision.
type Source struct {
	Connection Connection
	// Err is why the data source cannot be used, nil when it can. It is a value so that the
	// caller answers the errors of the request first.
	Err error
}

// Decided is what a permission decision grants a query, G, and the data source of the query.
type Decided[G any] struct {
	Grant  G
	Source Source
}

// DecidedSources is Decided for a query that reads several data sources.
type DecidedSources[G any] struct {
	Grant   G
	Sources []Source
}

// Bootstrap is the data source a process creates when its signal has no default one.
type Bootstrap struct {
	Name   string
	Signal Signal
	Kind   string
	Config entityext.Settings
	// Secret is the secret JSON object in plain text, nil for none. The store encrypts it. Do
	// not log it.
	Secret json.RawMessage
}
