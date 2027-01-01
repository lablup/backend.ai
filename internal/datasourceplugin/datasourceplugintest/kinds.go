// Package datasourceplugintest builds the checks of the data source plugins for the tests.
package datasourceplugintest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	datasourcevictorialogs "github.com/lablup/backend.ai/internal/datasourceplugin/victorialogs"
)

// Kinds returns the checks of the built-in data source plugins.
func Kinds(t *testing.T) *datasourceplugin.Kinds {
	t.Helper()
	registry := datasourceplugin.NewRegistry()
	provider, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := datasourceplugin.Register(registry, provider); err != nil {
		t.Fatal(err)
	}
	logs, err := datasourcevictorialogs.NewProvider(datasourcevictorialogs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := datasourceplugin.Register(registry, logs); err != nil {
		t.Fatal(err)
	}
	kinds, err := datasourceplugin.NewKinds(registry)
	if err != nil {
		t.Fatal(err)
	}
	return kinds
}
