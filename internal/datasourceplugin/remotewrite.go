package datasourceplugin

import (
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// RemoteWrites reads where a Collector sends the metrics of a data source from the plugin of its
// kind. Build it with NewRemoteWrites.
type RemoteWrites struct {
	registry *Registry
}

// NewRemoteWrites returns the RemoteWrites of the plugins of registry.
func NewRemoteWrites(registry *Registry) (*RemoteWrites, error) {
	if registry == nil {
		return nil, errors.New("remote writes: Registry is required")
	}
	return &RemoteWrites{registry: registry}, nil
}

// RemoteWrite returns where to send the metrics of conn, and false when it names no address.
func (w *RemoteWrites) RemoteWrite(conn datasource.Connection) (datasource.RemoteWrite, bool, error) {
	ext, ok := w.registry.Get(entityext.Name(conn.Kind))
	if !ok {
		return datasource.RemoteWrite{}, false, fmt.Errorf("data source %s: the plugin %q is not registered", conn.Name, conn.Kind)
	}
	source, err := ext.Spec.Provider.Configure(Config{Settings: conn.Config, Secret: conn.Secret})
	if err != nil {
		return datasource.RemoteWrite{}, false, fmt.Errorf("data source %s: %w", conn.Name, err)
	}
	writer, ok := source.(RemoteWriter)
	if !ok {
		return datasource.RemoteWrite{}, false, nil
	}
	write, ok := writer.RemoteWrite()
	return write, ok, nil
}
