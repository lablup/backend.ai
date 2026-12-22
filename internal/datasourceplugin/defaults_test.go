package datasourceplugin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type reader struct {
	conn  datasource.Connection
	found bool
}

func (r reader) Default(context.Context, datasource.Signal) (datasource.Connection, bool, error) {
	return r.conn, r.found, nil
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
