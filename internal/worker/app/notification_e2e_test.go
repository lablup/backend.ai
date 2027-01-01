package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
	notificationjob "github.com/lablup/backend.ai/internal/worker/notification"
)

// recordingSender records the messages it is asked to send.
type recordingSender struct {
	types []string
	sent  []notificationdispatch.Message
}

func (s *recordingSender) Types() []string { return s.types }

func (s *recordingSender) Send(_ context.Context, m notificationdispatch.Message) error {
	s.sent = append(s.sent, m)
	return nil
}

func notificationJob(t *testing.T, pool *pgxpool.Pool, sender *recordingSender) *notificationjob.Job {
	t.Helper()
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := workernotification.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	j, err := notificationjob.New(notificationjob.Deps{
		Store: store, Sender: sender, Renderer: notificationdispatch.NewRenderer(), Clock: reconcile.SystemClock{},
	}, notificationjob.Options{Overlap: 2 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// A rule that reports the end of a session and a session that ends: one message is sent and a
// delivery is recorded as succeeded. A new Job on the same database, as after a restart right
// after the send, sends nothing.
func TestSessionTerminatedIsSentOnceAcrossARestart(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	channel, rule, session, history := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	execSQL(t, pool, `INSERT INTO notification_channels (id, name, type, settings, enabled) VALUES ($1, 'hook', 'webhook', '{"url":"http://example.com"}', true)`, channel)
	execSQL(t, pool, `INSERT INTO notification_rules (id, name, rule_type, channel_id, message_template, enabled, delivered_until)
		VALUES ($1, 'ended', 'session.terminated', $2, '{{ .Data.session_name }} is {{ .Data.status }}', true, now() - interval '1 hour')`, rule, channel)
	insertSession(t, pool, session)
	execSQL(t, pool, `INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state, actor_type, result)
		VALUES ($1, now() - interval '5 minutes', now() - interval '5 minutes', 'session', $2, 'state', 'terminating', 'terminated', 'worker', 'success')`, history, session)

	sender := &recordingSender{types: []string{"webhook"}}
	if err := notificationJob(t, pool, sender).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || sender.sent[0].Body != "train is terminated" || sender.sent[0].HistoryID != history {
		t.Fatalf("sent = %+v, want one message \"train is terminated\" of the history row", sender.sent)
	}
	var status string
	var attempts int
	if err := pool.QueryRow(t.Context(), `SELECT status, attempts FROM notification_deliveries WHERE rule_id = $1 AND history_id = $2`, rule, history).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" || attempts != 1 {
		t.Errorf("delivery = %s after %d attempts, want succeeded after 1", status, attempts)
	}
	if err := notificationJob(t, pool, sender).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 {
		t.Errorf("sent %d messages after the restart, want 1", len(sender.sent))
	}
}

// insertSession makes a running session row. The foreign keys are off while it is inserted.
func insertSession(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`SET session_replication_role = replica`)
	defer exec(`RESET session_replication_role`)
	ref := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, 'train', 'interactive', 0, 0, 1, $2, $2, 'running', 'strict', '{}', 'running', now(), now())`, id, ref)
}
