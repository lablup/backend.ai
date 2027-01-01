package datasourceplugin

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// LogSource is the Source of a data source of the signal `log`. A call holds no database
// connection.
type LogSource interface {
	Source
	// Query runs q under its limits. Its errors are those of domain/logquery.
	Query(ctx context.Context, q logquery.Query) (logquery.Result, error)
}

// Logs queries a log data source a caller chose. Build it with NewLogs.
type Logs struct {
	registry *Registry
}

// NewLogs returns the Logs of the plugins of registry.
func NewLogs(registry *Registry) (*Logs, error) {
	if registry == nil {
		return nil, errors.New("logs: Registry is required")
	}
	return &Logs{registry: registry}, nil
}

// Query runs q on the data source of conn. One no plugin can query answers logquery.NoStore. A q
// that does not pass its Validate reaches no plugin.
func (l *Logs) Query(ctx context.Context, conn datasource.Connection, q logquery.Query) (logquery.Result, error) {
	if err := q.Validate(); err != nil {
		return logquery.Result{}, err
	}
	source, err := l.source(conn)
	if err != nil {
		return logquery.Result{}, err
	}
	return source.Query(ctx, q)
}

// source is the LogSource of conn.
func (l *Logs) source(conn datasource.Connection) (LogSource, error) {
	ext, ok := l.registry.Get(entityext.Name(conn.Kind))
	if !ok {
		return nil, logquery.NoStore(fmt.Errorf("data source %s: the plugin %q is not registered", conn.Name, conn.Kind))
	}
	src, err := ext.Spec.Provider.Configure(Config{Settings: conn.Config, Secret: conn.Secret})
	if err != nil {
		return nil, logquery.NoStore(fmt.Errorf("data source %s: %w", conn.Name, err))
	}
	logs, ok := src.(LogSource)
	if !ok {
		return nil, logquery.NoStore(fmt.Errorf("data source %s: the plugin %q queries no logs", conn.Name, conn.Kind))
	}
	return logs, nil
}
