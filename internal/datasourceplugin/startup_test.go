package datasourceplugin_test

import (
	"context"
	"log"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	"github.com/lablup/backend.ai/internal/dbtest"
	managerapp "github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	workerapp "github.com/lablup/backend.ai/internal/worker/app"
)

// messages is a slog.Handler that sends the message of every record.
type messages struct{ out chan string }

func (messages) Enabled(context.Context, slog.Level) bool { return true }

func (m messages) Handle(_ context.Context, r slog.Record) error {
	select {
	case m.out <- r.Message:
	default:
	}
	return nil
}

func (m messages) WithAttrs([]slog.Attr) slog.Handler { return m }

func (m messages) WithGroup(string) slog.Handler { return m }

func startManager(t *testing.T, pool *pgxpool.Pool, address string) {
	t.Helper()
	c, err := managerapp.Options{ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)}, MetricStoreURL: address}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := managerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// startWorker starts a worker and waits until it has found the default data source.
func startWorker(t *testing.T, pool *pgxpool.Pool, address string) {
	t.Helper()
	logs := messages{out: make(chan string, 1024)}
	previous, output := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(logs))
	defer func() {
		slog.SetDefault(previous)
		log.SetOutput(output)
	}()
	c, err := workerapp.Options{Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder", MetricStoreURL: address}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := workerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Stop(t.Context()) }()
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		select {
		case msg := <-logs.out:
			if msg == datasourceplugin.LogExists {
				return
			}
		case <-ctx.Done():
			t.Fatal("the worker did not find the default data source")
		}
	}
}

func TestStartingAgainKeepsTheOneDefaultDataSource(t *testing.T) {
	pool := dbtest.New(t)
	startManager(t, pool, "http://first:9090")
	startManager(t, pool, "http://second:9090")
	startWorker(t, pool, "http://third:9090")
	var n int
	var address string
	if err := pool.QueryRow(t.Context(), `SELECT count(*), min(config->>'query_url') FROM data_sources`).Scan(&n, &address); err != nil {
		t.Fatal(err)
	}
	if n != 1 || address != "http://first:9090" {
		t.Fatalf("%d data sources, address %s, want the first one only", n, address)
	}
}
