package datasourceplugin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

type reader struct {
	conn  datasource.Connection
	found bool
	err   error
}

func (r reader) Default(context.Context, datasource.Signal) (datasource.Connection, bool, error) {
	return r.conn, r.found, r.err
}

func TestADefaultDataSourceThatIsMissingOrHasNoPluginAnswers503(t *testing.T) {
	cases := map[string]reader{
		"no default data source": {},
		"an unregistered plugin": {conn: datasource.Connection{Name: "m", Kind: "gone"}, found: true},
	}
	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := datasourceplugin.NewDefaultMetrics(r, datasourceplugin.NewRegistry())
			if err != nil {
				t.Fatal(err)
			}
			_, err = m.Instant(t.Context(), "up", time.Now())
			var e *errcode.Error
			if !errors.As(err, &e) || e.Code() != "metric-preset_read_unavailable" {
				t.Fatalf("err = %v, want code metric-preset_read_unavailable", err)
			}
		})
	}
}

func TestADefaultDataSourceWithASecretThatCannotBeReadAnswers503(t *testing.T) {
	unreadable := &datasource.SecretError{Name: "m", Err: errors.New("no key")}
	m, err := datasourceplugin.NewDefaultMetrics(reader{found: true, err: unreadable}, datasourceplugin.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Instant(t.Context(), "1", time.Now())
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != "metric-preset_read_unavailable" || !strings.Contains(err.Error(), "the secret cannot be read") {
		t.Fatalf("err = %v, want unavailable with the secret as the reason", err)
	}
}

// notCreator creates no default data source and reads as reader.
type notCreator struct{ reader }

func (notCreator) EnsureDefault(context.Context, datasource.Bootstrap) (bool, error) {
	return false, nil
}

func TestNothingCreatedAndNoDefaultFoundLeavesTheSignalWithoutOne(t *testing.T) {
	done, err := datasourceplugin.EnsureDefault(t.Context(), notCreator{}, datasource.Bootstrap{Signal: datasource.SignalMetric})
	if err != nil || done {
		t.Fatalf("done = %v, err = %v, want no default", done, err)
	}
}

func TestAFailedReadOfTheDefaultDataSourceIsNotNotConfigured(t *testing.T) {
	failed := errors.New("database is down")
	m, err := datasourceplugin.NewDefaultMetrics(reader{err: failed}, datasourceplugin.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Instant(t.Context(), "up", time.Now())
	var down *metricpreset.StoreDownError
	if !errors.Is(err, failed) || errors.As(err, &down) {
		t.Fatalf("err = %v, want the error of the read as it is", err)
	}
}
