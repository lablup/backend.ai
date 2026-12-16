package workernotification_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
)

const overlap = 2 * time.Hour

// channelTypes are the channel types the test sender sends.
func channelTypes() []string { return []string{"webhook", "email"} }

type env struct {
	pool  *pgxpool.Pool
	store *workernotification.Store
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	s, err := workernotification.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, store: s}
}

func (e env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e env) channel(t *testing.T, channelType string, enabled bool, secret string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO notification_channels (id, name, type, settings, secret, enabled) VALUES ($1, 'c', $2, '{"url":"http://example.com"}', NULLIF($3, ''), $4)`,
		id, channelType, secret, enabled)
	return id
}

// rule makes an enabled rule that reads from an hour ago.
func (e env) rule(t *testing.T, channel uuid.UUID, ruleType string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO notification_rules (id, name, rule_type, channel_id, message_template, enabled, delivered_until)
		VALUES ($1, 'r', $2, $3, '{{ .Data.session_name }} {{ .Data.status }}', true, now() - interval '1 hour')`, id, ruleType, channel)
	return id
}

// session makes a session row. The foreign keys are off while it is inserted.
func (e env) session(t *testing.T, name string) uuid.UUID {
	t.Helper()
	conn, err := e.pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(t.Context(), `SET session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.Exec(t.Context(), `RESET session_replication_role`); err != nil {
			t.Error(err)
		}
	}()
	id, ref := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	_, err = conn.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, $2, 'interactive', 0, 0, 1, $3, $3, 'running', 'strict', '{}', 'running', now(), now())`, id, name, ref)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// historyRow is a transition_history row of the state of a target, age old.
type historyRow struct {
	targetType string
	target     uuid.UUID
	from, to   string
	result     string
	age        time.Duration
}

func (e env) history(t *testing.T, r historyRow) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state, actor_type, result)
		VALUES ($1, now() - make_interval(secs => $2::float8), now() - make_interval(secs => $2::float8), $3, $4, 'state', $5, $6, 'worker', $7)`,
		id, r.age.Seconds(), r.targetType, r.target, r.from, r.to, r.result)
	return id
}

func (e env) deliveries(t *testing.T, rule uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_deliveries WHERE rule_id = $1`, rule).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ruleID(id uuid.UUID) entity.NotificationRuleID {
	return entity.NewID[entity.NotificationRuleKind](id)
}

// The terminated session of a rule that reports termination is one due delivery with the values
// of its message; after the send is recorded it is not due again, and a read of the same rows
// adds nothing.
func TestCollectDueAndRecord(t *testing.T) {
	e := newEnv(t)
	channel := e.channel(t, "webhook", true, `{"signing_key":"k"}`)
	rule := e.rule(t, channel, "session.terminated")
	session := e.session(t, "train")
	e.history(t, historyRow{"session", session, "pending", "running", "success", 30 * time.Minute})
	terminated := e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})

	added, err := e.store.Collect(t.Context(), overlap, channelTypes())
	if err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want 1", added, err)
	}
	due, err := e.store.Due(t.Context(), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("Due() = %+v, %v, want one delivery", due, err)
	}
	d := due[0]
	if d.HistoryID != terminated || d.RuleType != notificationdispatch.RuleSessionTerminated || d.Channel.Type != "webhook" || d.Channel.Secret != `{"signing_key":"k"}` {
		t.Errorf("delivery = %+v, want the terminated row of the webhook channel with its secret", d)
	}
	if d.Data["session_name"] != "train" || d.Data["session_id"] != session.String() || d.Data["status"] != "terminated" {
		t.Errorf("data = %v, want the session name, id and status", d.Data)
	}
	if err := e.store.Succeeded(t.Context(), notificationdispatch.Ref{Rule: ruleID(rule), History: terminated}); err != nil {
		t.Fatal(err)
	}
	if due, err := e.store.Due(t.Context(), 10); err != nil || len(due) != 0 {
		t.Errorf("Due() after the send = %+v, %v, want none", due, err)
	}
	if added, err := e.store.Collect(t.Context(), overlap, channelTypes()); err != nil || added != 0 {
		t.Errorf("Collect() again = %d, %v, want 0", added, err)
	}
	var status string
	var attempts int
	if err := e.pool.QueryRow(t.Context(), `SELECT status, attempts FROM notification_deliveries WHERE rule_id = $1`, rule).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" || attempts != 1 {
		t.Errorf("delivery = %s after %d attempts, want succeeded after 1", status, attempts)
	}
}

// A row before the read position, a row that did not change the state, a failed transition and
// a row of another rule type are not collected.
func TestCollectPicksOnlyTheRuleTypesRows(t *testing.T) {
	e := newEnv(t)
	rule := e.rule(t, e.channel(t, "webhook", true, ""), "session.started")
	session := e.session(t, "s")
	started := e.history(t, historyRow{"session", session, "creating", "running", "success", 10 * time.Minute})
	e.history(t, historyRow{"session", session, "creating", "running", "success", 3 * time.Hour})
	e.history(t, historyRow{"session", session, "running", "running", "success", 9 * time.Minute})
	e.history(t, historyRow{"session", session, "creating", "running", "failure", 8 * time.Minute})
	e.history(t, historyRow{"session", session, "running", "terminated", "success", 7 * time.Minute})
	e.history(t, historyRow{"deployment", uuid.Must(uuid.NewV7()), "creating", "running", "success", 6 * time.Minute})

	added, err := e.store.Collect(t.Context(), overlap, channelTypes())
	if err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want 1", added, err)
	}
	due, err := e.store.Due(t.Context(), 10)
	if err != nil || len(due) != 1 || due[0].HistoryID != started {
		t.Errorf("Due() = %+v, %v, want the started row", due, err)
	}
	if n := e.deliveries(t, rule); n != 1 {
		t.Errorf("deliveries = %d, want 1", n)
	}
}

// A disabled rule, a rule of a disabled channel and a rule of a disabled channel type add no
// delivery.
func TestCollectSkipsDisabled(t *testing.T) {
	e := newEnv(t)
	session := e.session(t, "s")
	e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})
	disabledChannel := e.rule(t, e.channel(t, "webhook", false, ""), "session.terminated")
	disabledRule := e.rule(t, e.channel(t, "webhook", true, ""), "session.terminated")
	e.exec(t, `UPDATE notification_rules SET enabled = false WHERE id = $1`, disabledRule)
	e.exec(t, `INSERT INTO entity_extensions (kind, name, enabled) VALUES ('notification_channel', 'email', false)`)
	disabledType := e.rule(t, e.channel(t, "email", true, ""), "session.terminated")

	added, err := e.store.Collect(t.Context(), overlap, channelTypes())
	if err != nil || added != 0 {
		t.Fatalf("Collect() = %d, %v, want 0", added, err)
	}
	for name, rule := range map[string]uuid.UUID{"channel": disabledChannel, "rule": disabledRule, "type": disabledType} {
		if n := e.deliveries(t, rule); n != 0 {
			t.Errorf("disabled %s: %d deliveries, want 0", name, n)
		}
	}
}

// A failed attempt keeps the delivery pending until its next time; a given-up delivery is no
// longer due. A result of a delivery that is not pending changes nothing.
func TestRetryAndFailed(t *testing.T) {
	e := newEnv(t)
	rule := e.rule(t, e.channel(t, "webhook", true, ""), "session.terminated")
	session := e.session(t, "s")
	history := e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})
	ref := notificationdispatch.Ref{Rule: ruleID(rule), History: history}
	if _, err := e.store.Collect(t.Context(), overlap, channelTypes()); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Retry(t.Context(), ref, time.Now().Add(time.Hour), "down"); err != nil {
		t.Fatal(err)
	}
	if due, err := e.store.Due(t.Context(), 10); err != nil || len(due) != 0 {
		t.Fatalf("Due() before the next time = %+v, %v, want none", due, err)
	}
	e.exec(t, `UPDATE notification_deliveries SET next_attempt_at = now() - interval '1 second' WHERE rule_id = $1`, rule)
	due, err := e.store.Due(t.Context(), 10)
	if err != nil || len(due) != 1 || due[0].Attempts != 1 {
		t.Fatalf("Due() at the next time = %+v, %v, want one delivery after 1 attempt", due, err)
	}
	if err := e.store.Failed(t.Context(), ref, "gave up"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.Succeeded(t.Context(), ref); err != nil {
		t.Fatal(err)
	}
	var status, reason string
	if err := e.pool.QueryRow(t.Context(), `SELECT status, error_message FROM notification_deliveries WHERE rule_id = $1`, rule).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || reason != "gave up" {
		t.Errorf("delivery = %s, %q, want failed and the reason", status, reason)
	}
}

// A rule of a channel type no sender sends and a rule of a rule type the worker does not send add
// no delivery, and their read position moves, so a sender added later does not report the past.
func TestCollectMovesThePositionOfARuleItDoesNotSend(t *testing.T) {
	e := newEnv(t)
	session := e.session(t, "s")
	e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})
	noSender := e.rule(t, e.channel(t, "email", true, ""), "session.terminated")
	notSent := e.rule(t, e.channel(t, "webhook", true, ""), "custom.not-sent")

	added, err := e.store.Collect(t.Context(), time.Minute, []string{"webhook"})
	if err != nil || added != 0 {
		t.Fatalf("Collect() = %d, %v, want 0", added, err)
	}
	for name, rule := range map[string]uuid.UUID{"channel type": noSender, "rule type": notSent} {
		var moved bool
		if err := e.pool.QueryRow(t.Context(), `SELECT delivered_until > now() - interval '5 minutes' FROM notification_rules WHERE id = $1`, rule).Scan(&moved); err != nil {
			t.Fatal(err)
		}
		if !moved || e.deliveries(t, rule) != 0 {
			t.Errorf("%s: moved = %v, deliveries = %d, want a moved position and no delivery", name, moved, e.deliveries(t, rule))
		}
	}
}

// artifact makes a registry, an artifact and a revision with a digest and a verification result.
func (e env) artifact(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var registry, artifact, revision uuid.UUID
	q := func(sql string, dest *uuid.UUID, args ...any) {
		t.Helper()
		if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	q(`INSERT INTO artifact_registries (name, type, url) VALUES ($1, 'huggingface', 'https://hf.co') RETURNING id`, &registry, name)
	q(`INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', $1, $2, false, 'ready') RETURNING id`, &artifact, name, registry)
	q(`INSERT INTO artifact_revisions (artifact_id, version, state, digest, verification_result)
		VALUES ($1, 'v1', 'available', 'sha256:abc', '{"ok":true}') RETURNING id`, &revision, artifact)
	return revision
}

// A rule type that names no state (the deployment rule) collects every state change: the
// empty state lists reach the query as empty arrays, not NULL.
func TestCollectRuleWithNoStateLists(t *testing.T) {
	e := newEnv(t)
	rule := e.rule(t, e.channel(t, "webhook", true, ""), "deployment.state.changed")
	target := uuid.Must(uuid.NewV7())
	e.history(t, historyRow{"deployment", target, "creating", "ready", "success", 10 * time.Minute})
	e.history(t, historyRow{"deployment", target, "ready", "ready", "success", 9 * time.Minute})
	if added, err := e.store.Collect(t.Context(), overlap, channelTypes()); err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want the one state change", added, err)
	}
	if n := e.deliveries(t, rule); n != 1 {
		t.Errorf("deliveries = %d, want 1", n)
	}
}

// The end of an import is one delivery with the values of the artifact: the import that
// finished and the one that failed, each with its status and success. A move that is not the end
// of an import (a cleanup, an approval) is not collected.
func TestCollectArtifactDownloadCompleted(t *testing.T) {
	e := newEnv(t)
	e.rule(t, e.channel(t, "webhook", true, ""), "artifact.download.completed")
	revision := e.artifact(t, "llama")
	finished := e.history(t, historyRow{"artifact_revision", revision, "verifying", "available", "success", 20 * time.Minute})
	failed := e.history(t, historyRow{"artifact_revision", revision, "pulling", "failed", "failure", 10 * time.Minute})
	e.history(t, historyRow{"artifact_revision", revision, "needs_approval", "available", "success", 9 * time.Minute})
	e.history(t, historyRow{"artifact_revision", revision, "available", "cleaning", "success", 8 * time.Minute})
	e.history(t, historyRow{"artifact_revision", revision, "verifying", "failed", "failure", 3 * time.Hour})

	added, err := e.store.Collect(t.Context(), overlap, channelTypes())
	if err != nil || added != 2 {
		t.Fatalf("Collect() = %d, %v, want 2", added, err)
	}
	due, err := e.store.Due(t.Context(), 10)
	if err != nil || len(due) != 2 {
		t.Fatalf("Due() = %+v, %v, want two deliveries", due, err)
	}
	byHistory := map[uuid.UUID]notificationdispatch.Due{due[0].HistoryID: due[0], due[1].HistoryID: due[1]}
	for history, want := range map[uuid.UUID]map[string]string{
		finished: {"status": "available", "success": "true"},
		failed:   {"status": "failed", "success": "false"},
	} {
		d, ok := byHistory[history]
		if !ok {
			t.Fatalf("no delivery of the history row %s", history)
		}
		for k, v := range map[string]string{
			"artifact_name": "llama", "artifact_type": "model", "registry_type": "huggingface", "version": "v1",
			"digest": "sha256:abc", "status": want["status"], "success": want["success"],
		} {
			if d.Data[k] != v {
				t.Errorf("%s: data[%s] = %q, want %q", history, k, d.Data[k], v)
			}
		}
		if !strings.Contains(d.Data["verification_result"], `"ok"`) || d.Data["artifact_id"] == "" || d.Data["registry_id"] == "" {
			t.Errorf("%s: data = %v, want the verification result and the ids", history, d.Data)
		}
	}
}

// A pending delivery whose rule or channel was turned off after it was added is not due.
func TestDueLeavesOutADeliveryOfARuleThatIsOff(t *testing.T) {
	e := newEnv(t)
	channel := e.channel(t, "webhook", true, "")
	rule := e.rule(t, channel, "session.terminated")
	session := e.session(t, "s")
	e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})
	if _, err := e.store.Collect(t.Context(), overlap, channelTypes()); err != nil {
		t.Fatal(err)
	}
	for name, off := range map[string]string{
		"rule":    `UPDATE notification_rules SET enabled = false WHERE id = $1`,
		"channel": `UPDATE notification_channels SET enabled = false WHERE id = $1`,
	} {
		id := rule
		if name == "channel" {
			id = channel
		}
		e.exec(t, off, id)
		if due, err := e.store.Due(t.Context(), 10); err != nil || len(due) != 0 {
			t.Errorf("%s off: Due() = %+v, %v, want none", name, due, err)
		}
		e.exec(t, strings.Replace(off, "false", "true", 1), id)
	}
	if due, err := e.store.Due(t.Context(), 10); err != nil || len(due) != 1 {
		t.Errorf("all on: Due() = %+v, %v, want one delivery", due, err)
	}
}

// A delivery put off with Retry stays pending after the read position of its rule has moved
// past its change, and is due again when its time comes.
func TestRetryOutlivesTheReadPosition(t *testing.T) {
	e := newEnv(t)
	rule := e.rule(t, e.channel(t, "webhook", true, ""), "session.terminated")
	session := e.session(t, "s")
	history := e.history(t, historyRow{"session", session, "running", "terminated", "success", 10 * time.Minute})
	ref := notificationdispatch.Ref{Rule: ruleID(rule), History: history}
	const short = time.Second
	if added, err := e.store.Collect(t.Context(), short, channelTypes()); err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want 1", added, err)
	}
	if err := e.store.Retry(t.Context(), ref, time.Now().Add(time.Hour), "down"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Collect(t.Context(), short, channelTypes()); err != nil {
		t.Fatal(err)
	}
	var past bool
	if err := e.pool.QueryRow(t.Context(), `SELECT d.history_created_at < r.delivered_until FROM notification_deliveries d JOIN notification_rules r ON r.id = d.rule_id WHERE d.rule_id = $1`, rule).Scan(&past); err != nil || !past {
		t.Fatalf("the position is past the change = %v, %v, want true", past, err)
	}
	e.exec(t, `UPDATE notification_deliveries SET next_attempt_at = now() - interval '1 second' WHERE rule_id = $1`, rule)
	if due, err := e.store.Due(t.Context(), 10); err != nil || len(due) != 1 || due[0].HistoryID != history {
		t.Errorf("Due() = %+v, %v, want the delayed delivery", due, err)
	}
}
