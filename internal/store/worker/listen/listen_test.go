package listenstore_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
	listenstore "github.com/lablup/backend.ai/internal/store/worker/listen"
)

const (
	waitLimit = 10 * time.Second
	// fastRetry and shortIdle keep the reconnect and the ping within the test time.
	fastRetry = 10 * time.Millisecond
	shortIdle = 20 * time.Millisecond
)

// start runs a Listener on the database of a new pool until the test ends.
func start(t *testing.T, o listenstore.Options) (*listenstore.Listener, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	return run(t, dbtest.URL(t, pool), o), pool
}

// run runs a Listener that connects to rawURL until the test ends.
func run(t *testing.T, rawURL string, o listenstore.Options) *listenstore.Listener {
	t.Helper()
	cfg, err := db.Options{URL: rawURL}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenstore.New(cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	// The context of the test ends before the cleanup runs, so Run returns then.
	done := make(chan error, 1)
	go func() { done <- l.Run(t.Context()) }()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
	})
	return l
}

func next(t *testing.T, l *listenstore.Listener) worker.Notification {
	t.Helper()
	select {
	case n := <-l.Notifications():
		return n
	case <-time.After(waitLimit):
		t.Fatal("timed out waiting for a notification")
		panic("unreachable")
	}
}

func notify(t *testing.T, pool *pgxpool.Pool, payload string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `SELECT pg_notify($1, $2)`, wakeup.Channel, payload); err != nil {
		t.Fatal(err)
	}
}

// terminate ends the listening connection from the server side, as a restart or a failover
// of the database does.
func terminate(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	tag, err := pool.Exec(t.Context(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND query = $1`, "LISTEN "+wakeup.Channel)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("terminated %d connections, want 1", tag.RowsAffected())
	}
}

func TestNewRejectsANegativeOption(t *testing.T) {
	for _, o := range []listenstore.Options{{Retry: -1}, {ConnectTimeout: -1}, {Idle: -1}, {PingTimeout: -1}, {Buffer: -1}} {
		if _, err := listenstore.New(db.Config{}, o); err == nil {
			t.Errorf("%+v was accepted", o)
		}
	}
}

func TestListenerSendsConnectedThenTheTypes(t *testing.T) {
	l, pool := start(t, listenstore.Options{})
	if n := next(t, l); !n.Connected {
		t.Fatalf("first notification = %+v, want Connected", n)
	}
	notify(t, pool, "domain")
	notify(t, pool, "project")
	for _, want := range []worker.Notification{{Type: "domain"}, {Type: "project"}} {
		if n := next(t, l); n != want {
			t.Fatalf("notification = %+v, want %+v", n, want)
		}
	}
}

func TestListenerConnectsAgainAfterTheConnectionIsLost(t *testing.T) {
	l, pool := start(t, listenstore.Options{Retry: fastRetry})
	next(t, l)
	terminate(t, pool)
	if n := next(t, l); !n.Connected {
		t.Fatalf("notification after the loss = %+v, want Connected", n)
	}
	notify(t, pool, "domain")
	if n := next(t, l); n.Type != "domain" {
		t.Fatalf("notification after reconnecting = %+v, want domain", n)
	}
}

func TestListenerKeepsAnIdleConnectionThatAnswersThePing(t *testing.T) {
	l, pool := start(t, listenstore.Options{Retry: fastRetry, Idle: shortIdle})
	next(t, l)
	// The server sleeps over several idle waits, each followed by a ping.
	if _, err := pool.Exec(t.Context(), `SELECT pg_sleep(0.2)`); err != nil {
		t.Fatal(err)
	}
	notify(t, pool, "domain")
	if n := next(t, l); n != (worker.Notification{Type: "domain"}) {
		t.Fatalf("notification = %+v, want domain on the same connection", n)
	}
}

func TestListenerConnectsAgainWhenTheConnectionStopsAnswering(t *testing.T) {
	pool := dbtest.New(t)
	p := newProxy(t, dbtest.URL(t, pool), false)
	l := run(t, p.url, listenstore.Options{Retry: fastRetry, Idle: shortIdle, PingTimeout: shortIdle})
	next(t, l)
	// The connection stays open and answers nothing, as after a failover; a new one works.
	p.stall()
	if n := next(t, l); !n.Connected {
		t.Fatalf("notification after the ping failed = %+v, want Connected", n)
	}
	notify(t, pool, "domain")
	if n := next(t, l); n.Type != "domain" {
		t.Fatalf("notification after reconnecting = %+v, want domain", n)
	}
}

func TestListenerConnectsAgainWhenTheServerDoesNotAnswerTheConnect(t *testing.T) {
	pool := dbtest.New(t)
	p := newProxy(t, dbtest.URL(t, pool), true)
	run(t, p.url, listenstore.Options{Retry: fastRetry, ConnectTimeout: shortIdle})
	for range 2 {
		p.awaitAccept(t)
	}
}
