package datasourceplugintest_test

import (
	"context"
	"log"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/datasourceplugin"
	datasourceprometheus "github.com/lablup/backend.ai/internal/datasourceplugin/prometheus"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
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

// captureLogs sends the messages of the default logger to the returned handler until the test ends.
func captureLogs(t *testing.T) messages {
	t.Helper()
	logs := messages{out: make(chan string, 1024)}
	previous, output := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(logs))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(output)
	})
	return logs
}

// startWorker starts a worker and waits until it has found the default data source.
func startWorker(t *testing.T, pool *pgxpool.Pool, address string) {
	t.Helper()
	logs := captureLogs(t)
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
	pool := migrationtest.New(t)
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

// A worker whose data source cannot be created starts, warns once over its attempts and creates it
// when the name is free.
func TestAWorkerCreatesTheDefaultDataSourceOnALaterAttempt(t *testing.T) {
	pool := migrationtest.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO data_sources (name, signal, kind) VALUES ($1, 'metric', 'prometheus')`, datasourceprometheus.DefaultName); err != nil {
		t.Fatal(err)
	}
	logs := captureLogs(t)
	c, err := workerapp.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder",
		MetricStoreURL: "http://first:9090", DataSourceRetry: 10 * time.Millisecond,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := workerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	next := func() string {
		t.Helper()
		select {
		case msg := <-logs.out:
			return msg
		case <-ctx.Done():
			t.Fatal("the worker did not log the message the test waits for")
			return ""
		}
	}
	warnings, again, freed := 0, 0, false
	for msg := next(); msg != datasourceplugin.LogCreated; msg = next() {
		switch {
		case msg == datasourceplugin.LogNameTaken:
			warnings++
		case strings.HasSuffix(msg, "still missing, trying again"):
			again++
		}
		if again >= 3 && !freed {
			if _, err := pool.Exec(t.Context(), `UPDATE data_sources SET name = 'other'`); err != nil {
				t.Fatal(err)
			}
			freed = true
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings of the taken name, want one", warnings)
	}
}

func TestAWorkerWarnsAgainWhenTheCauseOfTheFailureChanges(t *testing.T) {
	pool := migrationtest.New(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`ALTER TABLE data_sources RENAME TO data_sources_away`)
	logs := captureLogs(t)
	c, err := workerapp.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder",
		MetricStoreURL: "http://first:9090", DataSourceRetry: 10 * time.Millisecond,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := workerapp.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	warnings, again, stage := 0, 0, 0
	for created := false; !created; {
		select {
		case msg := <-logs.out:
			switch {
			case msg == datasourceplugin.LogCreated:
				created = true
			case strings.HasSuffix(msg, "not checked or created, trying again"):
				warnings++
				again = 0
			case strings.HasSuffix(msg, "still missing, trying again"):
				again++
			}
		case <-ctx.Done():
			t.Fatalf("stage %d: the worker did not log the message the test waits for", stage)
		}
		switch {
		case stage == 0 && warnings == 1 && again >= 3:
			// Both statements run in one transaction, so no attempt succeeds between them.
			exec(`ALTER TABLE data_sources_away RENAME TO data_sources; ALTER TABLE data_sources RENAME COLUMN is_default TO is_default_away`)
			stage = 1
		case stage == 1 && warnings == 2 && again >= 3:
			exec(`ALTER TABLE data_sources RENAME COLUMN is_default_away TO is_default`)
			stage = 2
		}
	}
	if warnings != 2 {
		t.Errorf("%d warnings of the failure, want one for each cause", warnings)
	}
}
