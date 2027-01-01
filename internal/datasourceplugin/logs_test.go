package datasourceplugin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
)

// checkOnly is a plugin of the signal `log` whose Source queries nothing.
type checkOnly struct{ shape entityext.Shape }

func (c checkOnly) Descriptor() datasourceplugin.Descriptor {
	return datasourceplugin.Descriptor{Name: "check_only", Signal: datasource.SignalLog, Settings: c.shape}
}

func (checkOnly) Configure(datasourceplugin.Config) (datasourceplugin.Source, error) {
	return checkOnly{}, nil
}

func (checkOnly) Check(context.Context) error { return nil }

func TestLogsWithoutTheQueryContractIsNoStore(t *testing.T) {
	registry := datasourceplugin.NewRegistry()
	shape, err := entityext.NewShape[struct{}](nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := datasourceplugin.Register(registry, checkOnly{shape: shape}); err != nil {
		t.Fatal(err)
	}
	logs, err := datasourceplugin.NewLogs(registry)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"check_only", "not_registered"} {
		_, err := logs.Query(t.Context(), datasource.Connection{Name: "logs", Kind: kind}, logquery.Query{})
		if !errors.Is(err, errcode.Unavailable) {
			t.Errorf("%s: got %v, want Unavailable", kind, err)
		}
	}
}
