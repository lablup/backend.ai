package datasource

import (
	"encoding/json"
	"fmt"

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

// Format prints the connection without its secret and its config, whatever the verb.
func (c Connection) Format(s fmt.State, _ rune) {
	_, _ = fmt.Fprintf(s, "{ID:%s Name:%s Kind:%s}", c.ID.UUID(), c.Name, c.Kind)
}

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
