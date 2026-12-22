// Package datasource holds the types of a data source (BEP-1097): a store of metrics or logs that
// is registered in the database. A data source is a global object that is neither an entity nor a
// field, so it has no permission type (BEP-1102). The package does not open a transaction or run
// SQL.
package datasource

import (
	"encoding/json"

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
