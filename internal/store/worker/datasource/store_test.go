package workerdatasource_test

import (
	"testing"

	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workerdatasource "github.com/lablup/backend.ai/internal/store/worker/datasource"
)

func TestTheWorkerCreatesAndReadsTheDefaultDataSource(t *testing.T) {
	pool := dbtest.New(t)
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerdatasource.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.Default(t.Context(), datasource.SignalMetric); err != nil || found {
		t.Fatalf("found = %v, err = %v, want none", found, err)
	}
	b, err := datasourceprometheus.Bootstrap("http://reader:pa55word@prometheus:9090")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		if created, err := s.EnsureDefault(t.Context(), b); err != nil || created != want {
			t.Fatalf("start %d: created = %v, err = %v", i, created, err)
		}
	}
	conn, found, err := s.Default(t.Context(), datasource.SignalMetric)
	if err != nil || !found || conn.Kind != "prometheus" || string(conn.Secret) != string(b.Secret) {
		t.Fatalf("default = %+v, %v, %v", conn, found, err)
	}
}
