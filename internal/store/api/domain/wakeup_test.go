package domainstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// listen starts a connection that listens on the wake-up channel and runs the notifier of e.
func (e *env) listen(t *testing.T) *pgx.Conn {
	t.Helper()
	cfg, err := db.Options{URL: dbtest.URL(t, e.pool)}.Complete()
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
	done := make(chan error, 1)
	go func() { done <- e.wake.Run(t.Context()) }()
	t.Cleanup(func() {
		// The context of the test ends before the cleanup runs, so Run is returning.
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return conn
}

// wait returns the payloads received within d.
func wait(conn *pgx.Conn, d time.Duration) []string {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var payloads []string
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return payloads
		}
		payloads = append(payloads, n.Payload)
	}
}

// A purge request that changes desired_state wakes the domain reconciler once.
func TestPurgeRequestNotifiesTheDomainType(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	e.setLife(t, d.ID, lifeDeleted)
	conn := e.listen(t)

	if _, err := e.store.Purge(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	got := wait(conn, time.Second)
	if len(got) != 1 || got[0] != string(domain.Type()) {
		t.Errorf("notifications = %v, want one of %q", got, domain.Type())
	}
}
