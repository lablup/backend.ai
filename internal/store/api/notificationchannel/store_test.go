package notificationchannelstore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	notificationchannelstore "github.com/lablup/backend.ai/internal/store/api/notificationchannel"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// switcher records the switch of a channel type and answers the state it set.
type switcher struct {
	all     bool
	enabled map[entityext.Name]bool
}

func (s *switcher) ListsAll(context.Context) (bool, error) { return s.all, nil }

func (s *switcher) Enable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = true
	return entityext.State{Name: name, Enabled: true}, nil
}

func (s *switcher) Disable(_ context.Context, _ entityext.Kind, name entityext.Name) (entityext.State, error) {
	s.enabled[name] = false
	return entityext.State{Name: name, Enabled: false}, nil
}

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
	store       *notificationchannelstore.Store
	pool        *pgxpool.Pool
	switcher    *switcher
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
	reg, err := notificationchannel.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	sw := &switcher{enabled: map[entityext.Name]bool{}}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store, err := notificationchannelstore.New(notificationchannelstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: reg,
		Secrets:  secrets,
		Switcher: sw,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, holder := addUser(t, pool), addUser(t, pool)
	grantGlobal(t, pool, gate.GlobalID(), holder)
	return env{
		store: store, pool: pool, switcher: sw, adminUser: admin, global: gate.GlobalID(),
		admin: ctxOf(admin, rbac.Superadmin), user: ctxOf(addUser(t, pool), rbac.User),
		role: ctxOf(holder, rbac.User), mon: ctxOf(addUser(t, pool), rbac.Monitor),
	}
}

const signingKey = "super-secret-signing-key"

func webhookInput(name string) notificationchannel.CreateInput {
	return notificationchannel.CreateInput{
		Name: name, Type: "webhook",
		Settings: json.RawMessage(`{"url":"https://example.com/hook"}`),
		Secret:   json.RawMessage(`{"signing_key":"` + signingKey + `","headers":{"Authorization":"Bearer token-value"}}`),
	}
}

func TestCreateGetKeepsTheSecretOut(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, webhookInput("hook"))
	if err != nil {
		t.Fatal(err)
	}
	if created.CreatedBy == nil || *created.CreatedBy != e.adminUser || !created.Enabled {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"headers", "signing_key"}; strings.Join(got.SecretFields, ",") != strings.Join(want, ",") {
		t.Errorf("SecretFields = %v, want %v", got.SecretFields, want)
	}
	for _, v := range []notificationchannel.Channel{created, got} {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), signingKey) || strings.Contains(string(raw), "token-value") {
			t.Errorf("a response holds the secret: %s", raw)
		}
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM notification_channels WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "" {
		t.Error("the secret is not stored")
	}
}

func TestSearchGivesSecretFieldsNotSecret(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, webhookInput("with-secret")); err != nil {
		t.Fatal(err)
	}
	plain := webhookInput("without-secret")
	plain.Secret = nil
	if _, err := e.store.Create(e.admin, plain); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.GlobalSearch(e.admin, notificationchannel.SearchInput{})
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("GlobalSearch() = %+v, %v", res, err)
	}
	for _, v := range res.Items {
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), signingKey) {
			t.Errorf("a search item holds the secret: %s", raw)
		}
		switch v.Name {
		case "with-secret":
			if len(v.SecretFields) != 2 {
				t.Errorf("SecretFields = %v, want two", v.SecretFields)
			}
		case "without-secret":
			if v.SecretFields == nil || len(v.SecretFields) != 0 {
				t.Errorf("SecretFields = %v, want an empty list", v.SecretFields)
			}
		}
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	bad := webhookInput("bad-url")
	bad.Settings = json.RawMessage(`{"url":"ftp://x"}`)
	if _, err := e.store.Create(e.admin, bad); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("invalid settings = %v, want InvalidInput", err)
	}
	unknown := webhookInput("tape")
	unknown.Type = "tape"
	if _, err := e.store.Create(e.admin, unknown); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("an unknown type = %v, want InvalidInput", err)
	}
	badSecret := webhookInput("bad-secret")
	badSecret.Secret = json.RawMessage(`{"password":"x"}`)
	if _, err := e.store.Create(e.admin, badSecret); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a secret key the type does not know = %v, want InvalidInput", err)
	}
	login := notificationchannel.CreateInput{
		Name: "mail", Type: "email",
		Settings: json.RawMessage(`{"smtp_host":"h","smtp_port":25,"from_email":"a@example.com","to_emails":["b@example.com"],"username":"u"}`),
	}
	if _, err := e.store.Create(e.admin, login); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a login with no password = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.admin, webhookInput("taken")); err != nil {
		t.Fatal(err)
	}
}

func errcodeIs(err error, kind errcode.Kind) bool {
	k, ok := errcode.KindOf(err)
	return ok && k == kind
}

func TestNonAdminIsRefusedOnReadsAndWrites(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, webhookInput("hook"))
	if err != nil {
		t.Fatal(err)
	}
	name := "x"
	checks := map[string]error{}
	_, checks["create"] = e.store.Create(e.user, webhookInput("by-user"))
	_, checks["get"] = e.store.Get(e.user, created.ID)
	_, checks["update"] = e.store.Update(e.user, created.ID, notificationchannel.UpdateInput{Name: &name})
	_, checks["purge"] = e.store.Purge(e.user, created.ID)
	_, checks["search"] = e.store.GlobalSearch(e.user, notificationchannel.SearchInput{})
	res, err := e.store.BulkGet(e.user, []entity.NotificationChannelID{created.ID})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
		t.Errorf("BulkGet() = %+v, %v, want the channel in Failed", res, err)
	}
	for op, err := range checks {
		if !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("%s by a user = %v, want Forbidden", op, err)
		}
	}
}

func TestUpdateMergesTheSecret(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, webhookInput("hook"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{
		Secret: json.RawMessage(`{"signing_key":"replaced"}`),
	})
	if err != nil || len(got.SecretFields) != 2 {
		t.Fatalf("replace one key = %+v, %v, want both fields kept", got, err)
	}
	got, err = e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{
		Secret: json.RawMessage(`{"headers":null}`),
	})
	if err != nil || len(got.SecretFields) != 1 || got.SecretFields[0] != "signing_key" {
		t.Fatalf("remove one key = %+v, %v", got, err)
	}
	got, err = e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{
		Secret: json.RawMessage(`{"signing_key":null}`),
	})
	if err != nil || len(got.SecretFields) != 0 {
		t.Fatalf("remove the last key = %+v, %v", got, err)
	}
	var stored *string
	if err := e.pool.QueryRow(t.Context(), `SELECT secret FROM notification_channels WHERE id = $1`, created.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Errorf("a channel with no secret key stores NULL, got %q", *stored)
	}
}

func TestUpdateFields(t *testing.T) {
	e := newEnv(t)
	in := webhookInput("before")
	desc := "d"
	in.Description = &desc
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	name := "after"
	got, err := e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{
		Name: &name, Description: patch.Null[string](), Enabled: &off,
		Settings: json.RawMessage(`{"url":"https://other.example.com"}`),
	})
	if err != nil || got.Name != "after" || got.Description != nil || got.Enabled || !strings.Contains(string(got.Settings.JSON()), "other.example.com") {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if len(got.SecretFields) != 2 {
		t.Errorf("the secret stays when it is left out: %v", got.SecretFields)
	}
	if _, err := e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{Settings: json.RawMessage(`{"url":"x"}`)}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("invalid settings = %v, want InvalidInput", err)
	}
	if _, err := e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{Secret: json.RawMessage(`{"password":"x"}`)}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("a secret key the type does not know = %v, want InvalidInput", err)
	}
	empty, err := e.store.Update(e.admin, created.ID, notificationchannel.UpdateInput{})
	if err != nil || len(empty.SecretFields) != 2 {
		t.Errorf("an empty update = %+v, %v, want the row with its secret fields", empty, err)
	}
}

func addRule(t *testing.T, e env, channel entity.NotificationChannelID) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO notification_rules (id, name, rule_type, channel_id, message_template, enabled)
		VALUES ($1, 'r', 'session.started', $2, '', true)`, id, channel.UUID()); err != nil {
		t.Fatal(err)
	}
	provision(t, e.pool, e.global, entity.NewID[entity.NotificationRuleKind](id).Runtime())
	return id
}

func TestPurgeWithRulesIsAConflict(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, webhookInput("hook"))
	if err != nil {
		t.Fatal(err)
	}
	rule := addRule(t, e, created.ID)
	if _, err := e.store.Purge(e.admin, created.ID); !errcodeIs(err, errcode.Conflict) {
		t.Fatalf("Purge() = %v, want Conflict", err)
	}
	res, err := e.store.PartialBulkPurge(e.admin, []entity.NotificationChannelID{created.ID})
	if err != nil || len(res.Failed) != 1 || len(res.Successes) != 0 {
		t.Errorf("PartialBulkPurge() = %+v, %v; the channel with rules fails", res, err)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM notification_rules WHERE id = $1`, rule); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Errorf("a channel with no rule is purged: %v", err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("a purged channel = %v, want NotFound", err)
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, webhookInput("used"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, webhookInput("unused")); err != nil {
		t.Fatal(err)
	}
	addRule(t, e, used.ID)
	yes, no := true, false
	name := "used"
	cases := []struct {
		name   string
		filter notificationchannel.Filter
		want   []string
	}{
		{"name equals", notificationchannel.Filter{Name: &query.StringFilter{Equals: &name}}, []string{"used"}},
		{"rules exist", notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{Exists: &yes}}, []string{"used"}},
		{"no rules", notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{Exists: &no}}, []string{"unused"}},
		{"some enabled rule", notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{Some: &notificationchannel.RuleFilter{Enabled: &yes}}}, []string{"used"}},
		{"none enabled rule", notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{None: &notificationchannel.RuleFilter{Enabled: &yes}}}, []string{"unused"}},
		{"every rule disabled", notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{Every: &notificationchannel.RuleFilter{Enabled: &no}}}, []string{"unused"}},
		{"enabled", notificationchannel.Filter{Enabled: &yes}, []string{"unused", "used"}},
	}
	for _, c := range cases {
		res, err := e.store.GlobalSearch(e.admin, notificationchannel.SearchInput{
			Filter: c.filter,
			Order:  []query.Order[notificationchannel.OrderField]{{Field: notificationchannel.OrderName, Direction: query.Asc}},
		})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got []string
		for _, v := range res.Items {
			got = append(got, v.Name)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	empty := notificationchannel.Filter{Rules: &notificationchannel.RuleRelationFilter{Some: &notificationchannel.RuleFilter{}}}
	if _, err := e.store.GlobalSearch(e.admin, notificationchannel.SearchInput{Filter: empty}); !errcodeIs(err, errcode.InvalidInput) {
		t.Errorf("an empty some = %v, want InvalidInput", err)
	}
}

func TestTypes(t *testing.T) {
	e := newEnv(t)
	list, err := e.store.Types(e.user)
	if err != nil || len(list) != 2 {
		t.Fatalf("Types() = %+v, %v, want webhook and email", list, err)
	}
	for _, d := range list {
		if len(d.SecretFields) == 0 {
			t.Errorf("%s lists no secret field", d.Name)
		}
	}
	on, err := e.store.EnableType(e.admin, notificationchannel.Email)
	if err != nil || on.Name != notificationchannel.Email || !e.switcher.enabled[notificationchannel.Email] {
		t.Errorf("EnableType() = %+v, %v", on, err)
	}
	if _, err := e.store.DisableType(e.admin, notificationchannel.Email); err != nil || e.switcher.enabled[notificationchannel.Email] {
		t.Errorf("DisableType() = %v", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := notificationchannelstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestRowsFillTheSearchPage(t *testing.T) {
	e := newEnv(t)
	if notificationchannelstore.FillerOf(e.store) == nil {
		t.Fatal("the rows of the search are not a Filler")
	}
}

// A user whose role holds READ and CREATE in the global scope reads and creates; one that holds
// nothing, a monitor included, is refused a write and a monitor reads.
func TestRoleOfTheGlobalScope(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.role, webhookInput("by-role"))
	if err != nil {
		t.Fatalf("Create() by a role with CREATE: %v", err)
	}
	if _, err := e.store.Get(e.role, created.ID); err != nil {
		t.Errorf("Get() by a role with READ: %v", err)
	}
	if res, err := e.store.GlobalSearch(e.role, notificationchannel.SearchInput{}); err != nil || res.Total != 1 {
		t.Errorf("GlobalSearch() by a role with READ = %+v, %v", res, err)
	}
	name := "x"
	if _, err := e.store.Update(e.role, created.ID, notificationchannel.UpdateInput{Name: &name}); !errcodeIs(err, errcode.Forbidden) {
		t.Errorf("Update() by a role with no UPDATE = %v, want Forbidden", err)
	}
	if _, err := e.store.Get(e.mon, created.ID); err != nil {
		t.Errorf("Get() by a monitor: %v", err)
	}
	writes := map[string]error{}
	_, writes["create"] = e.store.Create(e.mon, webhookInput("by-monitor"))
	_, writes["update"] = e.store.Update(e.mon, created.ID, notificationchannel.UpdateInput{Name: &name})
	_, writes["purge"] = e.store.Purge(e.mon, created.ID)
	for op, err := range writes {
		if !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("%s by a monitor = %v, want Forbidden", op, err)
		}
	}
}

func addDelivery(t *testing.T, e env, rule uuid.UUID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, next_attempt_at)
		VALUES ($1, gen_random_uuid(), now(), 'session', gen_random_uuid(), now())`, rule); err != nil {
		t.Fatal(err)
	}
}

func deliveryOf(t *testing.T, e env, rule uuid.UUID) (status, reason string) {
	t.Helper()
	var msg *string
	if err := e.pool.QueryRow(t.Context(), `SELECT status, error_message FROM notification_deliveries WHERE rule_id = $1`, rule).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if msg != nil {
		reason = *msg
	}
	return status, reason
}

// A channel turned on again, by Update or by PartialBulkUpdate, gives up the pending deliveries of
// its rules; one that stays on does not.
func TestReenableGivesUpThePendingDeliveriesOfItsRules(t *testing.T) {
	e := newEnv(t)
	on, off := true, false
	update := map[string]func(entity.NotificationChannelID, *bool) error{
		"Update": func(id entity.NotificationChannelID, enabled *bool) error {
			_, err := e.store.Update(e.admin, id, notificationchannel.UpdateInput{Enabled: enabled})
			return err
		},
		"PartialBulkUpdate": func(id entity.NotificationChannelID, enabled *bool) error {
			res, err := e.store.PartialBulkUpdate(e.admin, []notificationchannel.UpdateItem{{ID: id, Input: notificationchannel.UpdateInput{Enabled: enabled}}})
			if err == nil && len(res.Failed) != 0 {
				err = res.Failed[0].Err
			}
			return err
		},
	}
	for name, run := range update {
		created, err := e.store.Create(e.admin, webhookInput("hook-"+name))
		if err != nil {
			t.Fatal(err)
		}
		rule := addRule(t, e, created.ID)
		addDelivery(t, e, rule)
		for _, step := range []struct {
			enabled *bool
			want    string
		}{{&on, "pending"}, {&off, "pending"}, {&on, "failed"}} {
			if err := run(created.ID, step.enabled); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got, _ := deliveryOf(t, e, rule); got != step.want {
				t.Errorf("%s after enabled = %v: delivery = %s, want %s", name, *step.enabled, got, step.want)
			}
		}
		if _, reason := deliveryOf(t, e, rule); reason != "channel was turned off" {
			t.Errorf("%s: error_message = %q, want \"channel was turned off\"", name, reason)
		}
	}
}

// TestTarget gives an admin where the channel sends with the secret decrypted; a role with READ
// and no UPDATE, a user and a monitor are refused. SendTarget needs the READ only, and a
// channel that does not exist is not found.
func TestTestTargetNeedsUpdateAndSendTargetNeedsRead(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, webhookInput("hook"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.TestTarget(e.admin, created.ID)
	if err != nil || got.Type != "webhook" || !strings.Contains(got.Secret, signingKey) || !strings.Contains(string(got.Settings.JSON()), "https://example.com/hook") {
		t.Fatalf("TestTarget() = %+v, %v, want the webhook with its decrypted secret", got, err)
	}
	for name, ctx := range map[string]context.Context{"user": e.user, "role with READ": e.role, "monitor": e.mon} {
		if _, err := e.store.TestTarget(ctx, created.ID); !errcodeIs(err, errcode.Forbidden) {
			t.Errorf("TestTarget() by a %s = %v, want Forbidden", name, err)
		}
	}
	if _, err := e.store.SendTarget(e.role, created.ID); err != nil {
		t.Errorf("SendTarget() by a role with READ: %v", err)
	}
	if _, err := e.store.SendTarget(e.user, created.ID); !errcodeIs(err, errcode.Forbidden) {
		t.Errorf("SendTarget() by a user = %v, want Forbidden", err)
	}
	missing := entity.NewID[entity.NotificationChannelKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.TestTarget(e.admin, missing); !errcodeIs(err, errcode.NotFound) {
		t.Errorf("TestTarget() of a missing channel = %v, want NotFound", err)
	}
}

// A channel with no secret gives an empty one.
func TestTestTargetOfAChannelWithNoSecret(t *testing.T) {
	e := newEnv(t)
	in := webhookInput("plain")
	in.Secret = nil
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.store.TestTarget(e.admin, created.ID); err != nil || got.Secret != "" {
		t.Errorf("TestTarget() = %+v, %v, want an empty secret", got, err)
	}
}
