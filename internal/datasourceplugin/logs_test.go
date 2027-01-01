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

// queried is a plugin of the signal `log` that counts the queries it gets.
type queried struct {
	checkOnly
	calls *int
}

func (q queried) Descriptor() datasourceplugin.Descriptor {
	d := q.checkOnly.Descriptor()
	d.Name = "queried"
	return d
}

func (q queried) Configure(datasourceplugin.Config) (datasourceplugin.Source, error) { return q, nil }

func (q queried) Query(context.Context, logquery.Query) (logquery.Result, error) {
	*q.calls++
	return logquery.Result{}, nil
}

func TestLogsRejectsAConditionWithNoValue(t *testing.T) {
	shape, err := entityext.NewShape[struct{}](nil)
	if err != nil {
		t.Fatal(err)
	}
	registry := datasourceplugin.NewRegistry()
	calls := 0
	if err := datasourceplugin.Register(registry, queried{checkOnly: checkOnly{shape: shape}, calls: &calls}); err != nil {
		t.Fatal(err)
	}
	logs, err := datasourceplugin.NewLogs(registry)
	if err != nil {
		t.Fatal(err)
	}
	conn := datasource.Connection{Name: "logs", Kind: "queried"}
	empty := logquery.Query{Conditions: []logquery.Condition{{Label: logquery.LabelSession}}}
	if _, err := logs.Query(t.Context(), conn, empty); !errors.Is(err, errcode.Internal) || calls != 0 {
		t.Fatalf("got %v and %d calls, want Internal and no call", err, calls)
	}
	blank := logquery.Query{Conditions: []logquery.Condition{{Label: logquery.LabelSession, Values: []string{""}}}}
	if _, err := logs.Query(t.Context(), conn, blank); !errors.Is(err, errcode.Internal) || calls != 0 {
		t.Fatalf("got %v and %d calls, want Internal and no call", err, calls)
	}
	present := logquery.Query{Conditions: []logquery.Condition{{Label: logquery.LabelSession, Present: true}}}
	if _, err := logs.Query(t.Context(), conn, present); err != nil || calls != 1 {
		t.Fatalf("got %v and %d calls, want one call", err, calls)
	}
}
