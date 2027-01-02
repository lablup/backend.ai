package app_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// startAndStopServer starts a manager with the metric store of address and stops it.
func startAndStopServer(t *testing.T, pool *pgxpool.Pool, address string) {
	t.Helper()
	c, err := app.Options{ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)}, MetricStoreURL: address}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestStartingAgainKeepsTheOneDefaultDataSource(t *testing.T) {
	pool := migrationtest.New(t)
	startAndStopServer(t, pool, "http://first:9090")
	startAndStopServer(t, pool, "http://second:9090")
	var n int
	var address string
	if err := pool.QueryRow(t.Context(), `SELECT count(*), min(config->>'query_url') FROM data_sources`).Scan(&n, &address); err != nil {
		t.Fatal(err)
	}
	if n != 1 || address != "http://first:9090" {
		t.Fatalf("%d data sources, address %s, want the first one only", n, address)
	}
}
