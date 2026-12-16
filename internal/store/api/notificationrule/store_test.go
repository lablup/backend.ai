package notificationrulestore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	notificationrulestore "github.com/lablup/backend.ai/internal/store/api/notificationrule"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
	workernotification "github.com/lablup/backend.ai/internal/store/worker/notification"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func ctxOf(user entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// addUser makes a ready user in a new domain, which the foreign key of created_by needs.
func addUser(t *testing.T, pool *pgxpool.Pool) entity.UserID {
	t.Helper()
	name := "u" + uuid.Must(uuid.NewV7()).String()[24:]
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ($1::text, 'ready') RETURNING id),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text || '@example.com', d.id, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM d, rp, sp
		RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// grantGlobal gives the user a role of the global scope that holds READ and CREATE on the notification
// channels and the notification rules.
func grantGlobal(t *testing.T, pool *pgxpool.Pool, global entity.RuntimeID, user entity.UserID) {
	t.Helper()
	ctx := t.Context()
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('global-'||gen_random_uuid()::text, 'custom', 'ready', $1, $2) RETURNING id`, string(global.Type), global.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"notification_channel", "notification_rule"} {
		for _, b := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionCreate} {
			if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, typ, int16(b)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

// provision makes the graph node of a row inserted by hand, owned and governed by the global
// scope as a created row is.
func provision(t *testing.T, pool *pgxpool.Pool, global, id entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, id, []entity.RuntimeID{global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type env struct {
	store       *notificationrulestore.Store
	pool        *pgxpool.Pool
	admin, user context.Context
	role, mon   context.Context
	adminUser   entity.UserID
	global      entity.RuntimeID
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store, err := notificationrulestore.New(notificationrulestore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      gate,
		Audit:     dropAudit{},
		Graph:     graph.New(),
		Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, holder := addUser(t, pool), addUser(t, pool)
	grantGlobal(t, pool, gate.GlobalID(), holder)
	return env{
		store: store, pool: pool, adminUser: admin, global: gate.GlobalID(), admin: ctxOf(admin, rbac.Superadmin), user: ctxOf(addUser(t, pool), rbac.User),
		role: ctxOf(holder, rbac.User), mon: ctxOf(addUser(t, pool), rbac.Monitor),
	}
}

func (e env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// channel makes a webhook channel the rule tests point at.
func (e env) channel(t *testing.T) entity.NotificationChannelID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	e.exec(t, `INSERT INTO notification_channels (id, name, type, settings, enabled) VALUES ($1, 'c', 'webhook', '{"url":"http://example.com"}', true)`, id)
	cid := entity.NewID[entity.NotificationChannelKind](id)
	provision(t, e.pool, e.global, cid.Runtime())
	return cid
}

func (e env) rule(t *testing.T, channel entity.NotificationChannelID, name string) notificationrule.Rule {
	t.Helper()
	v, err := e.store.Create(e.admin, notificationrule.CreateInput{
		Name: name, RuleType: "session.started", ChannelID: channel, MessageTemplate: "{{.Data.session_name}} {{.Data.status}}",
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func errcodeIs(err error, kind errcode.Kind) bool {
	k, ok := errcode.KindOf(err)
	return ok && k == kind
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	ch := e.channel(t)
	created := e.rule(t, ch, "started")
	if created.CreatedBy == nil || *created.CreatedBy != e.adminUser || !created.Enabled || created.ChannelID != ch {
		t.Fatalf("created = %+v", created)
	}
	name := "renamed"
	tpl := "{{.Data.session_id}}"
	got, err := e.store.Update(e.admin, created.ID, notificationrule.UpdateInput{Name: &name, MessageTemplate: &tpl})
	if err != nil || got.Name != "renamed" || got.MessageTemplate != tpl {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	bad := "{{.Data.nope}}"
	if _, err := e.store.Update(e.admin, created.ID, notificationrule.UpdateInput{MessageTemplate: &bad}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a template with an unknown variable = %v, want InvalidInput", err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a purged rule = %v, want NotFound", err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	ch := e.channel(t)
	in := notificationrule.CreateInput{Name: "r", RuleType: "session.started", ChannelID: ch, MessageTemplate: "x"}
	missing := in
	missing.ChannelID = entity.NewID[entity.NotificationChannelKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Create(e.admin, missing); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a channel that does not exist = %v, want InvalidInput", err)
	}
	unknown := in
	unknown.RuleType = "session.exploded"
	if _, err := e.store.Create(e.admin, unknown); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("an unknown rule type = %v, want InvalidInput", err)
	}
	badTemplate := in
	badTemplate.MessageTemplate = "{{.Data.nope}}"
	if _, err := e.store.Create(e.admin, badTemplate); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("an unknown variable = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.user, in); !errcodeIs(err, errcode.Forbidden) {
		t.Errorf("a user = %v, want Forbidden", err)
	}
}

func TestNonAdminIsRefusedOnReadsAndWrites(t *testing.T) {
	e := newEnv(t)
	ch := e.channel(t)
	created := e.rule(t, ch, "r")
	name := "x"
	checks := map[string]error{}
	_, checks["get"] = e.store.Get(e.user, created.ID)
	_, checks["update"] = e.store.Update(e.user, created.ID, notificationrule.UpdateInput{Name: &name})
	_, checks["purge"] = e.store.Purge(e.user, created.ID)
	_, checks["search"] = e.store.GlobalSearch(e.user, notificationrule.SearchInput{})
	_, checks["search in channel"] = e.store.SearchInChannel(e.user, ch, notificationrule.SearchInput{})
	_, checks["deliveries"] = e.store.Deliveries(e.user, created.ID, notificationrule.DeliveryInput{})
	res, err := e.store.BulkGet(e.user, []entity.NotificationRuleID{created.ID})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
		t.Errorf("BulkGet() = %+v, %v, want the rule in Failed", res, err)
	}
	for op, err := range checks {
		if !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("%s by a user = %v, want Forbidden", op, err)
		}
	}
}

func readPosition(t *testing.T, e env, id entity.NotificationRuleID) time.Time {
	t.Helper()
	var at time.Time
	if err := e.pool.QueryRow(t.Context(), `SELECT delivered_until FROM notification_rules WHERE id = $1`, id.UUID()).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A rule that is turned on again reads the changes after that time only; one that stays on
// keeps its position.
func TestReenableMovesTheReadPosition(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "r")
	e.exec(t, `UPDATE notification_rules SET delivered_until = now() - interval '1 day' WHERE id = $1`, created.ID.UUID())
	old := readPosition(t, e, created.ID)
	on, off := true, false
	if _, err := e.store.Update(e.admin, created.ID, notificationrule.UpdateInput{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if got := readPosition(t, e, created.ID); !got.Equal(old) {
		t.Errorf("a rule that stays on moved its position to %v from %v", got, old)
	}
	if _, err := e.store.Update(e.admin, created.ID, notificationrule.UpdateInput{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if got := readPosition(t, e, created.ID); !got.Equal(old) {
		t.Errorf("turning a rule off moved its position to %v", got)
	}
	if _, err := e.store.Update(e.admin, created.ID, notificationrule.UpdateInput{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if got := readPosition(t, e, created.ID); time.Since(got) > time.Minute {
		t.Errorf("a rule turned on again reads from %v, want now", got)
	}
}

func TestCreateStartsReadingAtCreation(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "r")
	if got := readPosition(t, e, created.ID); time.Since(got) > time.Minute {
		t.Errorf("a new rule reads from %v, want now", got)
	}
}

func TestPurgeDeletesTheDeliveries(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "r")
	e.exec(t, `INSERT INTO notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, next_attempt_at)
		VALUES ($1, gen_random_uuid(), now(), 'session', gen_random_uuid(), now())`, created.ID.UUID())
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_deliveries WHERE rule_id = $1`, created.ID.UUID()).Scan(&n); err != nil || n != 0 {
		t.Errorf("deliveries after the purge = %d, %v, want 0", n, err)
	}
}

func TestDeliveriesAreNewestFirst(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "r")
	for i, age := range []string{"3 hours", "1 hour", "2 hours"} {
		e.exec(t, `INSERT INTO notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, status, attempts, error_message, created_at, updated_at, next_attempt_at)
			VALUES ($1, gen_random_uuid(), now(), 'session', gen_random_uuid(), CASE WHEN $3::boolean THEN 'failed' ELSE 'pending' END, 1, CASE WHEN $3::boolean THEN 'boom' END,
			now() - $2::interval, now(), now())`, created.ID.UUID(), age, i == 0)
	}
	res, err := e.store.Deliveries(e.admin, created.ID, notificationrule.DeliveryInput{})
	if err != nil || res.Total != 3 || len(res.Items) != 3 {
		t.Fatalf("Deliveries() = %+v, %v", res, err)
	}
	for i := 1; i < len(res.Items); i++ {
		if res.Items[i-1].CreatedAt.Before(res.Items[i].CreatedAt) {
			t.Errorf("deliveries are not newest first: %v", res.Items)
		}
	}
	var failed *notificationrule.Delivery
	for i, d := range res.Items {
		if d.Status == notificationrule.DeliveryFailed {
			failed = &res.Items[i]
		}
	}
	if failed == nil || failed.ErrorMessage == nil || *failed.ErrorMessage != "boom" {
		t.Errorf("the failed delivery = %+v", failed)
	}
	limit := 2
	page, err := e.store.Deliveries(e.admin, created.ID, notificationrule.DeliveryInput{Page: query.Page{Limit: &limit}})
	if err != nil || page.Total != 3 || len(page.Items) != 2 {
		t.Errorf("Deliveries() with a limit = %+v, %v", page, err)
	}
	if _, err := e.store.Deliveries(e.admin, entity.NewID[entity.NotificationRuleKind](uuid.Must(uuid.NewV7())), notificationrule.DeliveryInput{}); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a rule that does not exist = %v, want NotFound", err)
	}
}

func TestSearchAndSearchInChannel(t *testing.T) {
	e := newEnv(t)
	first, second := e.channel(t), e.channel(t)
	e.rule(t, first, "a")
	e.rule(t, first, "b")
	e.rule(t, second, "c")
	all, err := e.store.GlobalSearch(e.admin, notificationrule.SearchInput{})
	if err != nil || all.Total != 3 {
		t.Fatalf("GlobalSearch() = %+v, %v", all, err)
	}
	inFirst, err := e.store.SearchInChannel(e.admin, first, notificationrule.SearchInput{})
	if err != nil || inFirst.Total != 2 {
		t.Fatalf("SearchInChannel() = %+v, %v", inFirst, err)
	}
	for _, v := range inFirst.Items {
		if v.ChannelID != first {
			t.Errorf("rule %s is of another channel", v.Name)
		}
	}
	name := "b"
	one, err := e.store.SearchInChannel(e.admin, first, notificationrule.SearchInput{Filter: notificationrule.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || one.Total != 1 || one.Items[0].Name != "b" {
		t.Errorf("SearchInChannel() with a name = %+v, %v", one, err)
	}
	if _, err := e.store.SearchInChannel(e.admin, entity.NewID[entity.NotificationChannelKind](uuid.Must(uuid.NewV7())), notificationrule.SearchInput{}); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a channel that does not exist = %v, want NotFound", err)
	}
	byChannel, err := e.store.GlobalSearch(e.admin, notificationrule.SearchInput{Filter: notificationrule.Filter{
		ChannelID: &query.UUIDFilter{Equals: ptr(second.UUID())},
	}})
	if err != nil || byChannel.Total != 1 || byChannel.Items[0].Name != "c" {
		t.Errorf("filter by channel = %+v, %v", byChannel, err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestTypes(t *testing.T) {
	e := newEnv(t)
	list, err := e.store.Types(e.user)
	if err != nil || len(list) != 4 {
		t.Fatalf("Types() = %+v, %v", list, err)
	}
}

// A rule made through the store is read by the sender of the worker: the session that starts
// after it is a delivery with the values of its message.
func TestTheWorkerSendsARuleOfTheStore(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "r")
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := workernotification.New(e.pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	session := e.session(t, "train")
	e.exec(t, `INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state, actor_type, result)
		VALUES (gen_random_uuid(), now(), now(), 'session', $1, 'state', 'creating', 'running', 'worker', 'success')`, session)
	added, err := worker.Collect(t.Context(), 2*time.Hour, []string{"webhook", "email"})
	if err != nil || added != 1 {
		t.Fatalf("Collect() = %d, %v, want 1", added, err)
	}
	due, err := worker.Due(t.Context(), 10)
	if err != nil || len(due) != 1 || due[0].RuleID != created.ID || due[0].Data["session_name"] != "train" {
		t.Fatalf("Due() = %+v, %v", due, err)
	}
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

// The rule type names of the domain are the ones the sender of the worker reads.
func TestRuleTypesAreTheSendersTypes(t *testing.T) {
	var names []string
	for _, ty := range notificationrule.Types() {
		names = append(names, ty.Name)
	}
	want := []string{
		string(notificationdispatch.RuleSessionStarted), string(notificationdispatch.RuleSessionTerminated),
		string(notificationdispatch.RuleArtifactDownloadCompleted), string(notificationdispatch.RuleDeploymentStateChanged),
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("rule types = %v, want %v", names, want)
	}
	for _, s := range notificationdispatch.Sendable() {
		if err := notificationrule.CheckTemplate(errcode.Create, string(s), ""); err != nil {
			t.Errorf("the sendable type %s is refused: %v", s, err)
		}
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := notificationrulestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// A user whose role holds READ and CREATE in the global scope reads and creates rules; a monitor
// reads and is refused a write.
func TestRoleOfTheGlobalScope(t *testing.T) {
	e := newEnv(t)
	ch := e.channel(t)
	in := notificationrule.CreateInput{Name: "by-role", RuleType: "session.started", ChannelID: ch, MessageTemplate: "x"}
	created, err := e.store.Create(e.role, in)
	if err != nil {
		t.Fatalf("Create() by a role with CREATE: %v", err)
	}
	if _, err := e.store.Get(e.role, created.ID); err != nil {
		t.Errorf("Get() by a role with READ: %v", err)
	}
	if res, err := e.store.GlobalSearch(e.role, notificationrule.SearchInput{}); err != nil || res.Total != 1 {
		t.Errorf("GlobalSearch() by a role with READ = %+v, %v", res, err)
	}
	if res, err := e.store.SearchInChannel(e.role, ch, notificationrule.SearchInput{}); err != nil || res.Total != 1 {
		t.Errorf("SearchInChannel() by a role with READ = %+v, %v", res, err)
	}
	name := "x"
	if _, err := e.store.Update(e.role, created.ID, notificationrule.UpdateInput{Name: &name}); !errcodeIs(err, errcode.Forbidden) {
		t.Errorf("Update() by a role with no UPDATE = %v, want Forbidden", err)
	}
	if _, err := e.store.Get(e.mon, created.ID); err != nil {
		t.Errorf("Get() by a monitor: %v", err)
	}
	writes := map[string]error{}
	in.Name = "by-monitor"
	_, writes["create"] = e.store.Create(e.mon, in)
	_, writes["update"] = e.store.Update(e.mon, created.ID, notificationrule.UpdateInput{Name: &name})
	_, writes["purge"] = e.store.Purge(e.mon, created.ID)
	for op, err := range writes {
		if !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("%s by a monitor = %v, want Forbidden", op, err)
		}
	}
}

// The statement of the deliveries of a rule, newest first, reads through
// ix_notification_deliveries_rule_created_at: the scan under the Limit node names it.
func TestDeliveriesOrderIsServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	rule := e.rule(t, e.channel(t), "r")
	stmt, err := notificationrulestore.DeliveriesStatementOf(e.store, rule.ID, notificationrule.DeliveryInput{Skip: query.Skip{Total: true}})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(t.Context(), "EXPLAIN (FORMAT JSON) "+stmt.SQL, stmt.Args...).Scan(&raw); err != nil {
		t.Fatalf("explain: %v\n%s", err, stmt.SQL)
	}
	var plans []struct {
		Plan planNode `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 {
		t.Fatalf("plan = %s, %v", raw, err)
	}
	limit, ok := plans[0].Plan.find("Limit")
	if !ok {
		t.Fatalf("the plan has no Limit node:\n%s", raw)
	}
	if name, ok := limit.indexName(); !ok || name != "ix_notification_deliveries_rule_created_at" {
		t.Errorf("the scan under Limit uses the index %q, want ix_notification_deliveries_rule_created_at:\n%s", name, raw)
	}
}

// planNode is a node of the JSON plan of EXPLAIN.
type planNode struct {
	NodeType  string     `json:"Node Type"`
	IndexName string     `json:"Index Name"`
	Plans     []planNode `json:"Plans"`
}

// find returns the first node of the type, the root first.
func (n planNode) find(nodeType string) (planNode, bool) {
	if n.NodeType == nodeType {
		return n, true
	}
	for _, c := range n.Plans {
		if f, ok := c.find(nodeType); ok {
			return f, true
		}
	}
	return planNode{}, false
}

// indexName returns the index of the first scan of the node that names one.
func (n planNode) indexName() (string, bool) {
	if n.IndexName != "" {
		return n.IndexName, true
	}
	for _, c := range n.Plans {
		if name, ok := c.indexName(); ok {
			return name, true
		}
	}
	return "", false
}

func (e env) pendingDelivery(t *testing.T, rule entity.NotificationRuleID) {
	t.Helper()
	e.exec(t, `INSERT INTO notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, next_attempt_at)
		VALUES ($1, gen_random_uuid(), now(), 'session', gen_random_uuid(), now())`, rule.UUID())
}

func (e env) deliveryState(t *testing.T, rule entity.NotificationRuleID) (status, reason string) {
	t.Helper()
	var msg *string
	if err := e.pool.QueryRow(t.Context(), `SELECT status, error_message FROM notification_deliveries WHERE rule_id = $1`, rule.UUID()).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if msg != nil {
		reason = *msg
	}
	return status, reason
}

// A rule turned on again gives up its pending deliveries in the transaction of the update; a
// rule that was on keeps them.
func TestReenableGivesUpThePendingDeliveries(t *testing.T) {
	e := newEnv(t)
	on, off := true, false
	kept := e.rule(t, e.channel(t), "kept")
	e.pendingDelivery(t, kept.ID)
	if _, err := e.store.Update(e.admin, kept.ID, notificationrule.UpdateInput{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.deliveryState(t, kept.ID); status != "pending" {
		t.Errorf("a rule that stays on: delivery = %s, want pending", status)
	}
	turned := e.rule(t, e.channel(t), "turned")
	e.pendingDelivery(t, turned.ID)
	if _, err := e.store.Update(e.admin, turned.ID, notificationrule.UpdateInput{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.deliveryState(t, turned.ID); status != "pending" {
		t.Errorf("turning off: delivery = %s, want pending", status)
	}
	if _, err := e.store.Update(e.admin, turned.ID, notificationrule.UpdateInput{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if status, reason := e.deliveryState(t, turned.ID); status != "failed" || reason != "rule was turned off" {
		t.Errorf("turning on again: delivery = %s, %q, want failed, \"rule was turned off\"", status, reason)
	}
}

// TestTarget gives an admin the rule; a user, a monitor and a role with READ and no UPDATE are
// refused, and a rule that does not exist is not found.
func TestTestTargetNeedsUpdate(t *testing.T) {
	e := newEnv(t)
	created := e.rule(t, e.channel(t), "started")
	got, err := e.store.TestTarget(e.admin, created.ID)
	if err != nil || got.ID != created.ID || got.MessageTemplate != created.MessageTemplate || got.ChannelID != created.ChannelID {
		t.Fatalf("TestTarget() = %+v, %v, want the rule", got, err)
	}
	for name, ctx := range map[string]context.Context{"user": e.user, "monitor": e.mon} {
		if _, err := e.store.TestTarget(ctx, created.ID); !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("TestTarget() by a %s = %v, want Forbidden", name, err)
		}
	}
	missing := entity.NewID[entity.NotificationRuleKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.TestTarget(e.admin, missing); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("TestTarget() of a missing rule = %v, want NotFound", err)
	}
}
