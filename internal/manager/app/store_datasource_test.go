package app_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/datasourceplugin/datasourceplugintest"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/store/api/datasource/datasourcestoretest"
)

// The queries go to the default data source as the row is at each query.
func TestTheDefaultMetricsFollowTheRow(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	s := datasourcestoretest.New(t, pool, datasourceplugintest.Kinds(t)).Store
	registry := datasourceplugin.NewRegistry()
	provider, err := datasourceprometheus.NewProvider(datasourceprometheus.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := datasourceplugin.Register(registry, provider); err != nil {
		t.Fatal(err)
	}
	metrics, err := datasourceplugin.NewDefaultMetrics(s, registry)
	if err != nil {
		t.Fatal(err)
	}
	serve := func(value string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1,"` + value + `"]}}`))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	query := func() string {
		t.Helper()
		got, err := metrics.Instant(t.Context(), "1", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return got.Result[0].Values[0].Value
	}
	if _, err := metrics.Instant(t.Context(), "1", time.Now()); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v, want not configured", err)
	}
	if _, err := s.EnsureDefault(t.Context(), storeBootstrap(t, serve("1"))); err != nil {
		t.Fatal(err)
	}
	if got := query(); got != "1" {
		t.Fatalf("value = %s, want 1", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE data_sources SET config = jsonb_build_object('query_url', $1::text)`, serve("2")); err != nil {
		t.Fatal(err)
	}
	if got := query(); got != "2" {
		t.Fatalf("value = %s, want the changed address to apply", got)
	}
}

func storeBootstrap(t *testing.T, address string) datasource.Bootstrap {
	t.Helper()
	b, err := datasourceprometheus.Bootstrap(address)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
