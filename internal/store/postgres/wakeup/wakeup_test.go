package wakeup_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/wakeup"
)

func TestNewRejectsABadInput(t *testing.T) {
	if _, err := wakeup.New(nil, wakeup.Options{}); err == nil {
		t.Error("a nil db was accepted")
	}
	pool := dbtest.New(t)
	if _, err := wakeup.New(pool, wakeup.Options{Interval: -time.Millisecond}); err == nil {
		t.Error("a negative interval was accepted")
	}
}

// Marks of one type made within the interval are one notification, and each marked type has
// its own; a mark made after the send is a new notification.
func TestRunSendsOneNotificationForEachMarkedType(t *testing.T) {
	pool := dbtest.New(t)
	n, err := wakeup.New(pool, wakeup.Options{Interval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := postgres.Options{URL: dbtest.URL(t, pool)}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := postgres.OpenListener(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	if _, err := conn.Exec(t.Context(), "LISTEN "+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(run(t, n))

	n.Notify("domain")
	n.Notify("domain")
	n.Notify("user")
	got := map[string]int{}
	for range 2 {
		note, err := wait(conn, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		got[note]++
	}
	if got["domain"] != 1 || got["user"] != 1 {
		t.Errorf("notifications = %v, want one of each type", got)
	}
	if note, err := wait(conn, 300*time.Millisecond); err == nil {
		t.Errorf("an extra notification %q", note)
	}

	n.Notify(entity.Type("domain"))
	if note, err := wait(conn, time.Second); err != nil || note != "domain" {
		t.Errorf("after the send: %q, %v, want a new domain notification", note, err)
	}
}

func wait(conn *pgx.Conn, d time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	n, err := conn.WaitForNotification(ctx)
	if err != nil {
		return "", err
	}
	return n.Payload, nil
}

// run starts the notifier and returns the function that stops it and waits for it.
func run(t *testing.T, n *wakeup.Notifier) func() {
	done := make(chan error, 1)
	go func() { done <- n.Run(t.Context()) }()
	return func() {
		// The context of the test ends before the cleanup runs, so Run is returning.
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
