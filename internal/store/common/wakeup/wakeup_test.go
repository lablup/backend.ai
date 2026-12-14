package wakeup_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

func TestNewRejectsABadInput(t *testing.T) {
	if _, err := wakeup.New(nil, wakeup.Options{}); err == nil {
		t.Error("a nil conn was accepted")
	}
	pool := dbtest.New(t)
	if _, err := wakeup.New(pool, wakeup.Options{Interval: -time.Millisecond}); err == nil {
		t.Error("a negative interval was accepted")
	}
}

// listener returns a connection that listens on the wake-up channel of the database of pool.
func listener(t *testing.T, pool *pgxpool.Pool) *pgx.Conn {
	t.Helper()
	cfg, err := db.Options{URL: dbtest.URL(t, pool)}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.OpenListener(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	if _, err := conn.Exec(t.Context(), "LISTEN "+wakeup.Channel); err != nil {
		t.Fatal(err)
	}
	return conn
}

// The marks of one window are one notification for each type; a flush with no mark sends
// nothing, and a mark made after a flush is a new notification.
func TestFlushSendsOneNotificationForEachMarkedType(t *testing.T) {
	pool := dbtest.New(t)
	n, err := wakeup.New(pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	conn := listener(t, pool)

	n.Flush(t.Context())
	if note, err := wait(conn, 200*time.Millisecond); err == nil {
		t.Fatalf("a flush with no mark sent %q", note)
	}

	n.Notify("domain")
	n.Notify("domain")
	n.Notify("user")
	n.Flush(t.Context())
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
	if note, err := wait(conn, 200*time.Millisecond); err == nil {
		t.Errorf("an extra notification %q", note)
	}

	n.Notify(entity.Type("domain"))
	n.Flush(t.Context())
	if note, err := wait(conn, time.Second); err != nil || note != "domain" {
		t.Errorf("after the flush: %q, %v, want a new domain notification", note, err)
	}
}

// Run sends a mark at a tick and returns nil when its context is canceled.
func TestRunSendsTheMarkAndEndsOnCancel(t *testing.T) {
	pool := dbtest.New(t)
	n, err := wakeup.New(pool, wakeup.Options{Interval: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	conn := listener(t, pool)
	done := make(chan error, 1)
	func() {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() { done <- n.Run(ctx) }()
		n.Notify("domain")
		if note, err := wait(conn, 2*time.Second); err != nil || note != "domain" {
			t.Errorf("notification = %q, %v, want domain", note, err)
		}
	}()
	if err := <-done; err != nil {
		t.Errorf("Run = %v, want nil after cancel", err)
	}
}

// A notifier of another channel sends the payloads on that channel and none on the
// reconcile channel.
func TestAnotherChannelCarriesItsPayloads(t *testing.T) {
	pool := dbtest.New(t)
	n, err := wakeup.New(pool, wakeup.Options{Channel: "other_channel"})
	if err != nil {
		t.Fatal(err)
	}
	reconcile := listener(t, pool)
	cfg, err := db.Options{URL: dbtest.URL(t, pool)}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.OpenListener(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close(context.WithoutCancel(t.Context())) })
	if _, err := other.Exec(t.Context(), "LISTEN other_channel"); err != nil {
		t.Fatal(err)
	}

	n.NotifyPayload("payload-1")
	n.NotifyPayload("payload-1")
	n.Flush(t.Context())
	if note, err := wait(other, time.Second); err != nil || note != "payload-1" {
		t.Fatalf("other channel: %q, %v", note, err)
	}
	if note, err := wait(other, 200*time.Millisecond); err == nil {
		t.Errorf("an extra notification %q", note)
	}
	if note, err := wait(reconcile, 200*time.Millisecond); err == nil {
		t.Errorf("the reconcile channel got %q", note)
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
