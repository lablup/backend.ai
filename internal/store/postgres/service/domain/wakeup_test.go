package domainstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/wakeup"
)

// A bulk purge that changed an item notifies once, however many items changed, and an item
// that failed does not matter.
func TestBulkPurgeNotifiesOnceWhenAnItemChanged(t *testing.T) {
	e := newEnv(t)
	a := e.create(t, "first")
	b := e.create(t, "second")
	ready := e.create(t, "ready")
	e.setLife(t, a.ID, lifeDeleted)
	e.setLife(t, b.ID, lifeDeleted)
	conn := e.listen(t)

	res, err := e.store.PartialBulkPurge(e.admin, []entity.DomainID{a.ID, b.ID, ready.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || len(res.Failed) != 1 {
		t.Fatalf("result = %+v, want two successes and one failure", res)
	}
	got := wait(conn, time.Second)
	if len(got) != 1 || got[0] != string(domain.Type()) {
		t.Errorf("notifications = %v, want one of %q", got, domain.Type())
	}
}

// A bulk purge whose items are all repeats or failures notifies nothing.
func TestBulkPurgeWithoutAChangeNotifiesNothing(t *testing.T) {
	e := newEnv(t)
	requested := e.create(t, "requested")
	ready := e.create(t, "ready")
	// Set the request by SQL: a purge request of the store would mark the notifier.
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'deleted', deleted_at = now(), desired_state = 'purged' WHERE id = $1`, requested.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	conn := e.listen(t)

	res, err := e.store.PartialBulkPurge(e.admin, []entity.DomainID{requested.ID, ready.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("result = %+v, want one success and one failure", res)
	}
	if got := wait(conn, 500*time.Millisecond); len(got) != 0 {
		t.Errorf("notifications = %v, want none", got)
	}
}

// listen starts a connection that listens on the wake-up channel and runs the notifier of e.
func (e *env) listen(t *testing.T) *pgx.Conn {
	t.Helper()
	cfg, err := postgres.Options{URL: dbtest.URL(t, e.pool)}.Complete()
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

// Purge requests made within the collecting interval send one notification.
func TestPurgeRequestsWithinTheIntervalNotifyOnce(t *testing.T) {
	e := newEnv(t)
	a := e.create(t, "first")
	b := e.create(t, "second")
	e.setLife(t, a.ID, lifeDeleted)
	e.setLife(t, b.ID, lifeDeleted)
	conn := e.listen(t)

	if _, err := e.store.Purge(e.admin, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, b.ID); err != nil {
		t.Fatal(err)
	}
	got := wait(conn, time.Second)
	if len(got) != 1 || got[0] != string(domain.Type()) {
		t.Errorf("notifications = %v, want one of %q", got, domain.Type())
	}
}

// A repeated purge request, a refused one and a request of another kind send nothing.
func TestNoNotificationWithoutAChange(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	// Set the request by SQL: a purge request of the store would mark the notifier.
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'deleted', deleted_at = now(), desired_state = 'purged' WHERE id = $1`, d.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	other := e.create(t, "other")
	conn := e.listen(t)

	if _, err := e.store.Purge(e.admin, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.user, other.ID); err == nil {
		t.Fatal("a purge by a user succeeded")
	}
	if _, err := e.store.SoftDelete(e.admin, other.ID); err != nil {
		t.Fatal(err)
	}
	if got := wait(conn, 500*time.Millisecond); len(got) != 0 {
		t.Errorf("notifications = %v, want none", got)
	}
}
