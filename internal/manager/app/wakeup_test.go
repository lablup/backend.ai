package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/wakeup"
)

// wakeupFixture is a started server and a connection that listens on the wake-up channel
// of its database.
type wakeupFixture struct {
	t    *testing.T
	base string
	conn *pgx.Conn
}

func newWakeupFixture(t *testing.T) wakeupFixture {
	t.Helper()
	pool := dbtest.New(t)
	base := startedServerOn(t, pool)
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
	return wakeupFixture{t: t, base: base, conn: conn}
}

// mutate runs a GraphQL mutation of the domain with its id and returns the entityId of the result.
func (f wakeupFixture) mutate(field, arg string) string {
	f.t.Helper()
	query := `mutation { ` + field + `(` + arg + `) { entityId } }`
	b, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		f.t.Fatal(err)
	}
	r := as(f.t, "admin").do(http.MethodPost, f.base+app.APIPrefix+"/admin/gql", string(b))
	wantStatus(f.t, query, r, http.StatusOK)
	if r.body["errors"] != nil {
		f.t.Fatalf("%s: errors = %v", query, r.body["errors"])
	}
	data, _ := r.body["data"].(map[string]any)
	out, _ := data[field].(map[string]any)
	id, _ := out["entityId"].(string)
	return id
}

// softDeleted makes a soft deleted domain and returns its id.
func (f wakeupFixture) softDeleted(name string) string {
	f.t.Helper()
	id := f.mutate("adminCreateDomain", `input: {name: "`+name+`"}`)
	f.mutate("deleteDomain", `id: "`+id+`"`)
	return id
}

// received returns the payloads of the notifications that arrive within d.
func (f wakeupFixture) received(d time.Duration) []string {
	ctx, cancel := context.WithTimeout(f.t.Context(), d)
	defer cancel()
	var payloads []string
	for {
		n, err := f.conn.WaitForNotification(ctx)
		if err != nil {
			return payloads
		}
		payloads = append(payloads, n.Payload)
	}
}

func wantNotifications(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("notifications = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("notifications = %v, want %v", got, want)
		}
	}
}

// A purgeDomain request through the server notifies the domain type, and a repeat of the
// request notifies nothing.
func TestPurgeDomainNotifiesOnceAndNotAgain(t *testing.T) {
	f := newWakeupFixture(t)
	id := f.softDeleted("alpha")

	f.mutate("purgeDomain", `id: "`+id+`"`)
	wantNotifications(t, f.received(time.Second), "domain")

	f.mutate("purgeDomain", `id: "`+id+`"`)
	wantNotifications(t, f.received(500*time.Millisecond))
}

// Purge requests of two domains in a row arrive as one notification.
func TestPurgeOfTwoDomainsNotifiesOnce(t *testing.T) {
	f := newWakeupFixture(t)
	a, b := f.softDeleted("alpha"), f.softDeleted("beta")

	f.mutate("purgeDomain", `id: "`+a+`"`)
	f.mutate("purgeDomain", `id: "`+b+`"`)
	wantNotifications(t, f.received(time.Second), "domain")
}
