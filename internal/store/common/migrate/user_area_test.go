package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

// lastUserAreaMigration is the last migration of the area of the users, the permissions and the
// records: its tests stop there.
const lastUserAreaMigration = "records_settings"

// migrateWith runs the seed on a database of main, then applies the migrations of the area. The
// database is copied from a template that holds seedBeforeArea and the migrations of the other
// areas before the policy ones, which leave the tables of the seed as main wrote them.
func migrateWith(t *testing.T, seed string) (*sql.DB, error) {
	t.Helper()
	db := openSeeded(t, "unfinished_sessions", seedBeforeArea, "resource_slot_type_columns")
	mustExec(t, db, seed)
	return db, upThrough(t, db, lastUserAreaMigration)
}

func mustMigrate(t *testing.T, seed string) *sql.DB {
	t.Helper()
	db, err := migrateWith(t, seed)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// wantMigrateError expects the migrations to fail with a message that holds every part.
func wantMigrateError(t *testing.T, seed string, parts ...string) {
	t.Helper()
	_, err := migrateWith(t, seed)
	wantError(t, err, parts...)
}

func textOf(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s.String
}

// The ids of the rows the seeds insert.
const (
	uDomain = "0192a1b2-0000-7000-8000-0000000000d1"
	uUser   = "0192a1b2-0000-7000-8000-0000000000a1"
	uProj   = "0192a1b2-0000-7000-8000-0000000000b1"
)

// seedBeforeArea is the domain and the resource policies the users and projects need.
const seedBeforeArea = `
INSERT INTO public.domains (id, name, state) VALUES ('` + uDomain + `', 'd1', 'ready');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
	VALUES ('up', 0, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0);
INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
		max_containers_per_session, idle_timeout, allowed_vfolder_hosts, max_pending_session_resource_slots, max_priority,
		max_pending_session_count, max_concurrent_sftp_sessions)
	VALUES ('kp-default', true, 'UNLIMITED', '{}', 0, 3, 0, '{}', '{}', 5, 0, 1);
`

// projectNode is the node of the project that the roles are in.
const projectNode = `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', '` + uProj + `');
`

const insertUsers = `
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled) VALUES
	('0192a1b2-0000-7000-8000-000000000001', 'active', 'active@example.com', 'active', 'd1', '` + uDomain + `', 'user', 'up', false),
	('0192a1b2-0000-7000-8000-000000000002', 'inactive', 'inactive@example.com', 'inactive', 'd1', '` + uDomain + `', 'user', 'up', false),
	('0192a1b2-0000-7000-8000-000000000003', 'before', 'before@example.com', 'before-verification', 'd1', '` + uDomain + `', 'admin', 'up', false),
	('0192a1b2-0000-7000-8000-000000000004', 'deleted', 'deleted@example.com', 'deleted', 'd1', '` + uDomain + `', 'user', 'up', false),
	('0192a1b2-0000-7000-8000-000000000005', 'purging', 'purging@example.com', 'purging', 'd1', '` + uDomain + `', 'monitor', 'up', false),
	('0192a1b2-0000-7000-8000-000000000006', 'purgeerror', 'purgeerror@example.com', 'purge-error', 'd1', '` + uDomain + `', 'superadmin', 'up', false);
`

// A DB with users of every status gets the state and the flags of the spec table.
func TestMigration0046UserStatusSplitsIntoStateAndFlags(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, insertUsers)
	type want struct {
		state, desired            string
		active, verified, deleted bool
	}
	cases := map[string]want{
		"active":     {"ready", "", true, true, false},
		"inactive":   {"ready", "", false, true, false},
		"before":     {"ready", "", true, false, false},
		"deleted":    {"deleted", "", true, true, true},
		"purging":    {"purging", "purged", true, true, true},
		"purgeerror": {"purging", "purged", true, true, true},
	}
	for name, w := range cases {
		t.Run(name, func(t *testing.T) {
			var state string
			var desired sql.NullString
			var active, verified, deleted bool
			err := db.QueryRowContext(t.Context(),
				`SELECT state, desired_state, is_active, email_verified, deleted_at IS NOT NULL FROM public.users WHERE username = $1`, name).
				Scan(&state, &desired, &active, &verified, &deleted)
			if err != nil {
				t.Fatal(err)
			}
			if state != w.state || desired.String != w.desired || active != w.active || verified != w.verified || deleted != w.deleted {
				t.Errorf("got %s %q active=%v verified=%v deleted=%v, want %+v", state, desired.String, active, verified, deleted, w)
			}
		})
	}
	wantText(t, db, "admin", `SELECT role FROM public.users WHERE username = 'before'`)
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'users' AND column_name IN ('status', 'status_info', 'domain_name')`); n != 0 {
		t.Errorf("%d dropped columns of users remain", n)
	}
}

func TestMigration0046ProjectStateDomainAndDotfiles(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, `
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, status, is_active) VALUES
	('0192a1b2-0000-7000-8000-0000000000b1', 'live', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, 'active', true),
	('0192a1b2-0000-7000-8000-0000000000b2', 'off', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, 'active', false),
	('0192a1b2-0000-7000-8000-0000000000b3', 'gone', 'd1', 'model-store', 'pp', '{}', '{}', ''::bytea, 'deleted', true),
	('0192a1b2-0000-7000-8000-0000000000b4', 'purge', 'd1', 'personal', 'pp', '{}', '{}', '\x90'::bytea, 'purge-error', true),
	('0192a1b2-0000-7000-8000-0000000000b5', 'unset', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, 'active', NULL);
`)
	for name, want := range map[string]string{"unset": "deleted/", "live": "ready/", "off": "deleted/", "gone": "deleted/", "purge": "purging/purged"} {
		if got := textOf(t, db, `SELECT state || '/' || COALESCE(desired_state, '') FROM public.projects WHERE name = $1`, name); got != want {
			t.Errorf("project %s = %q, want %q", name, got, want)
		}
	}
	wantText(t, db, uDomain, `SELECT domain_id::text FROM public.projects WHERE name = 'live'`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.projects WHERE state = 'ready' AND deleted_at IS NOT NULL`)

	wantMigrateError(t, `
INSERT INTO public.projects (name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('kept', 'd1', 'general', 'pp', '{}', '{}', '\x91aa'::bytea);`, "projects with dotfiles and no auto generated file", "kept")
	wantMigrateError(t, `
INSERT INTO public.projects (name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles, status)
	VALUES ('odd', 'd1', 'general', 'pp', '{}', '{}', ''::bytea, 'archived');`, "projects with a status outside", "odd")
	wantMigrateError(t, `
INSERT INTO public.projects (name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('weird', 'd1', 'team', 'pp', '{}', '{}', ''::bytea);`, "projects with a type outside", "weird")
}

// A project-admin role that reads the session and the agent gets READ of the metric types,
// in the roles and in the presets.
func TestMigration0046MetricReadFollowsSessionAndAgent(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, projectNode+`
INSERT INTO public.role_presets (id, name, role_name_template, scope_type) VALUES ('0192a1b2-0000-7000-8000-0000000000c1', 'admin', '{{ scope.name }}-admin', 'project');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('0192a1b2-0000-7000-8000-0000000000c1', 'session', 1),
	('0192a1b2-0000-7000-8000-0000000000c1', 'session', 2),
	('0192a1b2-0000-7000-8000-0000000000c1', 'agent', 3),
	('0192a1b2-0000-7000-8000-0000000000c1', 'vfolder', 0);
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id, role_preset_id)
	VALUES ('0192a1b2-0000-7000-8000-0000000000e1', 'project-admin', 'system', 'active', 'project', '`+uProj+`', '0192a1b2-0000-7000-8000-0000000000c1');
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) VALUES
	('0192a1b2-0000-7000-8000-0000000000e1', 'session', 1, true),
	('0192a1b2-0000-7000-8000-0000000000e1', 'session', 2, true),
	('0192a1b2-0000-7000-8000-0000000000e1', 'agent', 1, false);`)
	const preset = `SELECT string_agg(entity_type || ':' || permission, ',' ORDER BY entity_type, permission) FROM public.role_permission_presets WHERE role_preset_id = '0192a1b2-0000-7000-8000-0000000000c1'`
	wantText(t, db, "agent:1,agent:2,agent_metric:1,session:1,session:2,session_metric:1", preset)
	wantText(t, db, "agent:1:false,session:1:true,session:2:true,session_metric:1:true",
		`SELECT string_agg(entity_type || ':' || permission || ':' || all_fields, ',' ORDER BY entity_type, permission) FROM public.permissions`)
}

func TestMigration0046RoleStatesAndUserRoleRelations(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, projectNode+insertUsers+`
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id) VALUES
	('0192a1b2-0000-7000-8000-0000000000e1', 'live', 'custom', 'active', 'project', '`+uProj+`'),
	('0192a1b2-0000-7000-8000-0000000000e2', 'off', 'custom', 'inactive', 'project', '`+uProj+`'),
	('0192a1b2-0000-7000-8000-0000000000e3', 'gone', 'system', 'deleted', 'project', '`+uProj+`');
INSERT INTO public.user_roles (user_id, role_id) VALUES ('0192a1b2-0000-7000-8000-000000000001', '0192a1b2-0000-7000-8000-0000000000e1');
INSERT INTO public.role_presets (name, scope_type, deleted_at) VALUES ('old', 'domain', now()), ('new', 'domain', NULL);`)
	for name, want := range map[string]string{"live": "ready/false", "off": "deleted/true", "gone": "deleted/true"} {
		if got := textOf(t, db, `SELECT state || '/' || (deleted_at IS NOT NULL) FROM public.roles WHERE name = $1`, name); got != want {
			t.Errorf("role %s = %q, want %q", name, got, want)
		}
	}
	wantText(t, db, "1", `SELECT count(*)::text FROM public.role_user_relations`)
	wantText(t, db, "deleted,ready", `SELECT string_agg(state, ',' ORDER BY state) FROM public.role_presets`)
}

func TestMigration0046RoleAreaFailureConditions(t *testing.T) {
	t.Parallel()
	wantMigrateError(t, projectNode+`INSERT INTO public.roles (name, source, status, scope_type, scope_id) VALUES ('x', 'custom', 'archived', 'project', '`+uProj+`');`,
		"roles with a status outside", "archived")
	wantMigrateError(t, projectNode+`INSERT INTO public.roles (name, source, status, scope_type, scope_id) VALUES ('x', 'plugin', 'active', 'project', '`+uProj+`');`,
		"roles with a source outside", "plugin")
	wantMigrateError(t, `INSERT INTO public.role_presets (name, role_name_template, scope_type) VALUES ('x', '{% if a %}b{% endif %}', 'domain');`,
		"role presets with a name template")
	wantMigrateError(t, `INSERT INTO public.role_presets (name, scope_type, auto_assign_to_owner) VALUES ('x', 'domain', true);`,
		"role presets that assign to the owner")
}

func TestMigration0046LoginTables(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.login_sessions (session_token, user_id, access_key, status) VALUES ('tok', '0192a1b2-0000-7000-8000-000000000001', 'AK', 'active');
INSERT INTO public.login_history (user_id, domain_name, result) VALUES
	('0192a1b2-0000-7000-8000-000000000001', 'd1', 'success'),
	('0192a1b2-0000-7000-8000-000000000001', 'gone', 'failed_blocked');`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.login_sessions`)
	wantText(t, db, uDomain, `SELECT domain_id::text FROM public.login_history WHERE result = 'success'`)
	wantText(t, db, "", `SELECT domain_id::text FROM public.login_history WHERE result = 'failed_blocked'`)

	wantMigrateError(t, insertUsers+`INSERT INTO public.login_history (user_id, domain_name, result) VALUES ('0192a1b2-0000-7000-8000-000000000001', 'd1', 'SUCCESS');`,
		"login history with a result outside", "SUCCESS")
	wantMigrateError(t, insertUsers+`INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('vfolder', '`+uProj+`');
INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id, status) VALUES ('a@example.com', 'vfolder', '`+uProj+`', 'maybe');`,
		"entity shares with a status outside", "maybe")
}

func TestMigration0046AppConfigDefinitionIDs(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, `
INSERT INTO public.app_config_definitions (config_name) VALUES ('theme'), ('limits');
INSERT INTO public.app_config_allow_list (config_name, scope_type, rank) VALUES ('theme', 'public', 0), ('theme', 'domain', 1);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '`+uDomain+`');
INSERT INTO public.app_config_fragments (config_name, scope_type, scope_id, config) VALUES
	('theme', 'domain', '`+uDomain+`', '{"color": "red"}'),
	('theme', 'domain', '0192a1b2-0000-7000-8000-0000000000ff', '{"color": "blue"}');`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.app_config_fragments f JOIN public.app_config_definitions d ON d.id = f.definition_id WHERE d.name = 'theme'`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.app_config_fragments`)
	wantText(t, db, "red", `SELECT settings ->> 'color' FROM public.app_config_fragments`)
	wantText(t, db, "2", `SELECT count(*)::text FROM public.app_config_allow_list a JOIN public.app_config_definitions d ON d.id = a.definition_id WHERE d.name = 'theme'`)

	wantMigrateError(t, `INSERT INTO public.app_config_definitions (config_name) VALUES ('x');
INSERT INTO public.app_config_allow_list (config_name, scope_type, rank) VALUES ('x', 'project', 0);`, "app config allow list items with a scope_type outside", "project")
}

func TestMigration0046RecordTables(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.audit_logs (operation, action_name, action_id, description, status, triggered_by) VALUES
	('read', 'a', gen_random_uuid(), 'd', 'success', '0192a1b2-0000-7000-8000-000000000001'),
	('read', 'b', gen_random_uuid(), 'd', 'denied', 'system'),
	('read', 'c', gen_random_uuid(), 'd', 'error', NULL);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('vfolder', '`+uProj+`');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('vfolder', '`+uProj+`', 'k', 'v'), ('vfolder', '0192a1b2-0000-7000-8000-0000000000ff', 'k', 'v');
INSERT INTO public.error_logs (severity, source, "user", is_read, message, context_lang, context_env, is_cleared) VALUES
	('error', 'manager', '0192a1b2-0000-7000-8000-000000000001', true, NULL, NULL, NULL, NULL),
	(NULL, NULL, NULL, NULL, 'm', 'en', '[]', false);
INSERT INTO public.event_logs (event_domain, event_name, domain_id) VALUES ('d', 'n', 'x');`)
	wantText(t, db, "0192a1b2-0000-7000-8000-000000000001,,", `SELECT string_agg(COALESCE(triggered_by::text, ''), ',' ORDER BY action_name) FROM public.audit_logs`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.entity_labels`)
	wantText(t, db, "error,error", `SELECT string_agg(severity, ',') FROM public.error_logs`)
	wantText(t, db, "{}", `SELECT context_env::text FROM public.error_logs WHERE message = 'm'`)
	wantText(t, db, "", `SELECT to_regclass('public.event_logs')::text`)
	wantText(t, db, "0192a1b2-0000-7000-8000-000000000001", `SELECT user_id::text FROM public.error_logs WHERE source = 'manager'`)

	wantMigrateError(t, `INSERT INTO public.audit_logs (operation, action_name, action_id, description, status) VALUES ('read', 'a', gen_random_uuid(), 'd', 'unknown');`,
		"audit logs with a status outside", "unknown")
}

func TestMigration0046NotificationConfigBecomesSettingsAndSecret(t *testing.T) {
	t.Parallel()
	const creator = "0192a1b2-0000-7000-8000-000000000001"
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.notification_channels (id, name, channel_type, config, enabled, created_by, created_at, updated_at) VALUES
	('0192a1b2-0000-7000-8000-0000000000f1', 'hook', 'webhook',
	 '{"url": "https://e.example/h", "method": "POST", "content_type": "application/json", "timeout": 5, "success_status_codes": [200, 204],
	   "headers": {"X-Trace": "t", "Authorization": "Bearer x", "X-Api-Key": "k", "Proxy-Authorization": "p", "COOKIE": "c", "X-Password": "w", "X-Auth": "a"}}', true, '`+creator+`', now(), now()),
	('0192a1b2-0000-7000-8000-0000000000f2', 'mail', 'email',
	 '{"smtp": {"host": "smtp.example", "port": 587, "use_tls": true, "timeout": 10},
	   "message": {"from_email": "a@example.com", "to_emails": ["b@example.com"], "subject_template": "s"},
	   "auth": {"username": "u", "password": "p"}}', true, '0192a1b2-0000-7000-8000-0000000000ee', now(), now());
INSERT INTO public.notification_rules (id, name, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at) VALUES
	('0192a1b2-0000-7000-8000-0000000000a9', 'r1', 'endpoint.lifecycle.changed', '0192a1b2-0000-7000-8000-0000000000f1', 't', true, '`+creator+`', now(), now()),
	('0192a1b2-0000-7000-8000-0000000000aa', 'r2', 'session.started', '0192a1b2-0000-7000-8000-0000000000f9', 't', true, '`+creator+`', now(), now());`)
	wantText(t, db, "true", `SELECT (settings = '{"url": "https://e.example/h", "headers": {"X-Trace": "t"}, "timeout_seconds": 5, "content_type": "application/json", "success_status_codes": [200, 204]}'::jsonb)::text
		FROM public.notification_channels WHERE name = 'hook'`)
	wantText(t, db, "true", `SELECT (secret::jsonb = '{"headers": {"X-Api-Key": "k", "Authorization": "Bearer x", "Proxy-Authorization": "p", "COOKIE": "c", "X-Password": "w", "X-Auth": "a"}}'::jsonb)::text FROM public.notification_channels WHERE name = 'hook'`)
	wantText(t, db, "true", `SELECT (secret::jsonb = '{"password": "p"}'::jsonb)::text FROM public.notification_channels WHERE name = 'mail'`)
	wantText(t, db, "smtp.example/587/u", `SELECT settings ->> 'smtp_host' || '/' || (settings ->> 'smtp_port') || '/' || (settings ->> 'username') FROM public.notification_channels WHERE name = 'mail'`)
	wantText(t, db, "", `SELECT created_by::text FROM public.notification_channels WHERE name = 'mail'`)
	wantText(t, db, "endpoint.lifecycle.changed", `SELECT rule_type FROM public.notification_rules`)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.notification_rules`)

	badChannel := func(channelType, config string) string {
		return insertUsers + `INSERT INTO public.notification_channels (name, channel_type, config, enabled, created_by, created_at, updated_at)
			VALUES ('x', '` + channelType + `', '` + config + `', true, '` + creator + `', now(), now());`
	}
	wantMigrateError(t, badChannel("webhook", `{"url": "u", "retries": 3}`), "unknown config key", "retries")
	wantMigrateError(t, badChannel("sms", `{}`), "unknown channel type", "sms")
}

func TestMigration0046RetentionPolicies(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, `
INSERT INTO public.retention_policies (category, retention_period, enabled) VALUES ('reconcile_history', interval '30 days', true), ('logs', interval '7 days', false);`)
	wantText(t, db, "logs,runtime_observations,transition_history", `SELECT string_agg(category, ',' ORDER BY category) FROM public.retention_policies`)
	wantText(t, db, "90 days/false", `SELECT retention_period::text || '/' || enabled FROM public.retention_policies WHERE category = 'runtime_observations'`)
	wantText(t, db, "true", `SELECT enabled::text FROM public.retention_policies WHERE category = 'transition_history'`)

	wantMigrateError(t, `INSERT INTO public.retention_policies (category, retention_period) VALUES ('logs', interval '12 hours');`, "shorter than one day", "logs")
	wantMigrateError(t, `INSERT INTO public.retention_policies (category, retention_period) VALUES ('logs', interval '36 hours');`, "not in whole days", "logs")
	wantMigrateError(t, `INSERT INTO public.retention_policies (category, retention_period) VALUES ('mystery', interval '3 days');`, "unknown category", "mystery")
}

// The migrations apply to a database with no rows.
func TestMigration0046AreaMigrationsApplyToAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, "")
	wantText(t, db, "", `SELECT to_regclass('public.event_logs')::text`)
	wantText(t, db, "", `SELECT to_regclass('public.association_groups_users')::text`)
	wantText(t, db, "role_user_relations", `SELECT to_regclass('public.role_user_relations')::text`)
}

// A JSON null in the config is a key that is not set.
func TestMigration0046NotificationNullConfigValuesAreNotKeys(t *testing.T) {
	t.Parallel()
	const creator = "0192a1b2-0000-7000-8000-000000000001"
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.notification_channels (name, channel_type, config, enabled, created_by, created_at, updated_at) VALUES
	('hook', 'webhook', '{"url": "https://e.example", "content_type": null, "timeout": null, "headers": null}', true, '`+creator+`', now(), now()),
	('mail', 'email', '{"smtp": {"host": "h", "port": null}, "message": null, "auth": {"username": null, "password": null}}', true, '`+creator+`', now(), now());`)
	wantText(t, db, "true", `SELECT (settings = '{"url": "https://e.example"}'::jsonb AND secret IS NULL)::text FROM public.notification_channels WHERE name = 'hook'`)
	wantText(t, db, "true", `SELECT (settings = '{"smtp_host": "h"}'::jsonb AND secret IS NULL)::text FROM public.notification_channels WHERE name = 'mail'`)
	wantText(t, db, "true", `SELECT (column_default = 'true')::text FROM information_schema.columns WHERE table_name = 'notification_channels' AND column_name = 'enabled'`)
	wantText(t, db, "true", `SELECT (column_default = 'true')::text FROM information_schema.columns WHERE table_name = 'notification_rules' AND column_name = 'enabled'`)
}

func TestMigration0046NotificationConfigFailureConditions(t *testing.T) {
	t.Parallel()
	const creator = "0192a1b2-0000-7000-8000-000000000001"
	insert := func(name, channelType, config string) string {
		return insertUsers + `INSERT INTO public.notification_channels (name, channel_type, config, enabled, created_by, created_at, updated_at)
			VALUES ('` + name + `', '` + channelType + `', '` + config + `', true, '` + creator + `', now(), now());`
	}
	wantMigrateError(t, insert("mailer", "email", `{"smtp": {"host": "h", "tls": true}}`), "unknown config key", "smtp.tls", "mailer")
	wantMigrateError(t, insert("mailer", "email", `{"sender": "x"}`), "unknown config key", "sender")
	wantMigrateError(t, insert("mailer", "email", `{"smtp": "h"}`), "smtp is not a JSON object", "mailer")
	wantMigrateError(t, insert("hooker", "webhook", `{"headers": ["a"]}`), "headers is not a JSON object", "hooker")
	wantMigrateError(t, insert("big", "webhook", `{"url": "`+strings.Repeat("a", 9000)+`"}`), "over the limit of 8192", "big")
}

// The checks and the unique constraints that the migrations add refuse a bad row.
func TestMigration0046AreaConstraintsRefuseBadRows(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, projectNode+insertUsers+`
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('`+uProj+`', 'p1', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0000-7000-8000-0000000000c1', 'p', 'domain');
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id) VALUES ('0192a1b2-0000-7000-8000-0000000000e1', 'r', 'custom', 'active', 'project', '`+uProj+`');
INSERT INTO public.user_roles (user_id, role_id) VALUES ('0192a1b2-0000-7000-8000-000000000001', '0192a1b2-0000-7000-8000-0000000000e1');
INSERT INTO public.app_config_definitions (config_name) VALUES ('theme');
INSERT INTO public.retention_policies (category, retention_period) VALUES ('logs', interval '7 days');`)
	cases := map[string]string{
		"user state":              `UPDATE public.users SET state = 'gone'`,
		"user deleted_at":         `UPDATE public.users SET state = 'deleted'`,
		"user role":               `UPDATE public.users SET role = 'owner'`,
		"user email":              `UPDATE public.users SET email = 'active@example.com' WHERE username = 'inactive'`,
		"project name":            `INSERT INTO public.projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts) VALUES ('p1', '` + uDomain + `', 'general', 'pp', '{}', '{}')`,
		"project type":            `UPDATE public.projects SET type = 'team'`,
		"project purge request":   `UPDATE public.projects SET state = 'purging', deleted_at = now()`,
		"login session token":     `INSERT INTO public.login_sessions (token_hash, user_id, status, expires_at) VALUES ('\x00'::bytea, '0192a1b2-0000-7000-8000-000000000001', 'active', now())`,
		"login session status":    `INSERT INTO public.login_sessions (token_hash, user_id, status, expires_at) VALUES (decode(repeat('00', 32), 'hex'), '0192a1b2-0000-7000-8000-000000000001', 'open', now())`,
		"login history result":    `INSERT INTO public.login_history (user_id, result) VALUES ('0192a1b2-0000-7000-8000-000000000001', 'ok')`,
		"masking mode":            `INSERT INTO public.client_ip_masking_policies (target_type, mode) VALUES ('default', 'blur')`,
		"masking target":          `INSERT INTO public.client_ip_masking_policies (target_type, mode) VALUES ('email', 'none')`,
		"allow list scope":        `INSERT INTO public.app_config_allow_list (definition_id, scope_type, rank) SELECT id, 'project', 0 FROM public.app_config_definitions`,
		"role source":             `INSERT INTO public.roles (name, source, state, scope_type, scope_id) VALUES ('x', 'plugin', 'ready', 'project', '` + uProj + `')`,
		"role permission preset":  `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) SELECT id, 'x', 3 FROM public.role_presets LIMIT 1`,
		"audit status":            `INSERT INTO public.audit_logs (operation, action_name, action_id, description, status) VALUES ('read', 'a', gen_random_uuid(), 'd', 'weird')`,
		"error log severity":      `INSERT INTO public.error_logs (severity, source, message, context_lang) VALUES ('fatal', 's', 'm', 'en')`,
		"retention period":        `UPDATE public.retention_policies SET retention_period = interval '1 hour'`,
		"notification settings":   `INSERT INTO public.notification_channels (name, type, settings, enabled) VALUES ('x', 'webhook', '[]', true)`,
		"notification delivery":   `INSERT INTO public.notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id, status) VALUES (gen_random_uuid(), gen_random_uuid(), now(), 't', gen_random_uuid(), 'pending')`,
		"entity share status":     `INSERT INTO public.entity_shares (recipient_email, target_entity_type, target_entity_id, status) VALUES ('a@example.com', 'vfolder', gen_random_uuid(), 'maybe')`,
		"role user relation twin": `INSERT INTO public.role_user_relations (user_id, role_id) SELECT user_id, role_id FROM public.role_user_relations LIMIT 1`,
	}
	for name, stmt := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := db.ExecContext(t.Context(), stmt); err == nil {
				t.Errorf("%s: the row was accepted", stmt)
			}
		})
	}
}

// The policy that the migration adds is in the graph: it owns and governs itself, and the
// global node owns and governs it.
func TestMigration0046NewRetentionPolicyIsInTheGraph(t *testing.T) {
	t.Parallel()
	db := mustMigrate(t, "")
	const node = `(SELECT id FROM public.virtual_entities WHERE entity_type = 'retention_policy' AND entity_id = 'b1e5f4a0-000a-4c10-8a01-00000000000a')`
	const global = `(SELECT v.id FROM public.virtual_entities v JOIN public.global_entities g ON g.id = v.entity_id AND g.name = 'global' WHERE v.entity_type = 'global')`
	for name, query := range map[string]string{
		"self own":       `SELECT count(*) FROM public.entity_memberships WHERE virtual_entity_id = ` + node + ` AND member_entity_id = ` + node + ` AND NOT capped`,
		"self govern":    `SELECT count(*) FROM public.scope_bindings WHERE virtual_entity_id = ` + node + ` AND scope_entity_id = ` + node + ` AND permission_cap IS NULL`,
		"global owns":    `SELECT count(*) FROM public.entity_memberships WHERE virtual_entity_id = ` + global + ` AND member_entity_id = ` + node + ` AND NOT capped`,
		"global governs": `SELECT count(*) FROM public.scope_bindings WHERE virtual_entity_id = ` + node + ` AND scope_entity_id = ` + global + ` AND permission_cap IS NULL`,
	} {
		if n := count(t, db, query); n != 1 {
			t.Errorf("%s: %d rows, want 1", name, n)
		}
	}
}

func TestMigration0046MoreFailureConditions(t *testing.T) {
	t.Parallel()
	wantMigrateError(t, projectNode+`INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0000-7000-8000-0000000000c1', 'p', 'domain');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES ('0192a1b2-0000-7000-8000-0000000000c1', 'session', -1);`,
		"negative permission")
	wantMigrateError(t, `INSERT INTO public.client_ip_masking_policies (target_type, mode) VALUES ('email', 'none');`,
		"client IP masking policies", "email")
	wantMigrateError(t, `INSERT INTO public.client_ip_masking_policies (target_type, mode) VALUES ('default', 'blur');`,
		"client IP masking policies", "blur")
	wantMigrateError(t, `INSERT INTO public.app_config_definitions (config_name) VALUES ('x');
INSERT INTO public.app_config_allow_list (config_name, scope_type, rank) VALUES ('x', 'public', 0);
INSERT INTO public.app_config_fragments (config_name, scope_type, config) VALUES ('x', 'public', '[1]');`,
		"app config fragments whose config is not a JSON object")
}

// A fragment of a scope that is gone is deleted with its node and its labels, and the
// membership of a user that the graph does not hold does not stop the migration.
func TestMigration0046OrphanFragmentLeavesNoNode(t *testing.T) {
	t.Parallel()
	const orphan = "0192a1b2-0000-7000-8000-0000000000ff"
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('`+uProj+`', 'p1', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.association_groups_users (user_id, group_id) VALUES ('0192a1b2-0000-7000-8000-000000000001', '`+uProj+`');
INSERT INTO public.app_config_definitions (config_name) VALUES ('theme');
INSERT INTO public.app_config_allow_list (config_name, scope_type, rank) VALUES ('theme', 'domain', 0);
INSERT INTO public.app_config_fragments (id, config_name, scope_type, scope_id, config)
	VALUES ('0192a1b2-0000-7000-8000-0000000000f7', 'theme', 'domain', '`+orphan+`', '{}');
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('app_config_fragment', '0192a1b2-0000-7000-8000-0000000000f7');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('app_config_fragment', '0192a1b2-0000-7000-8000-0000000000f7', 'k', 'v');`+goneEntityRows("app_config_fragment", "0192a1b2-0000-7000-8000-0000000000f7"))
	for _, q := range []string{
		`SELECT count(*) FROM public.roles WHERE scope_type = 'app_config_fragment'`,
		`SELECT count(*) FROM public.entity_shares WHERE target_entity_type = 'app_config_fragment'`,
		`SELECT count(*) FROM public.entity_labels WHERE key = 'role-label' OR key = 'share-label'`,
		`SELECT count(*) FROM public.app_config_fragments`,
		`SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'app_config_fragment'`,
		`SELECT count(*) FROM public.entity_labels WHERE entity_type = 'app_config_fragment'`,
		`SELECT count(*) FROM pg_class WHERE relname = 'association_groups_users'`,
	} {
		if n := count(t, db, q); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
}

// goneEntityRows is a role and a share of the entity with a label each.
func goneEntityRows(entityType, id string) string {
	return `
INSERT INTO public.roles (id, name, source, status, scope_type, scope_id) VALUES ('0192a1b2-0000-7000-8000-0000000000b1', 'gone-role', 'custom', 'active', '` + entityType + `', '` + id + `');
INSERT INTO public.entity_shares (id, recipient_email, target_entity_type, target_entity_id, status) VALUES ('0192a1b2-0000-7000-8000-0000000000b2', 'a@example.com', '` + entityType + `', '` + id + `', 'pending');
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('role', '0192a1b2-0000-7000-8000-0000000000b1'), ('entity_share', '0192a1b2-0000-7000-8000-0000000000b2');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES
	('role', '0192a1b2-0000-7000-8000-0000000000b1', 'role-label', 'v'),
	('entity_share', '0192a1b2-0000-7000-8000-0000000000b2', 'share-label', 'v');`
}

// A rule of a channel that is gone is deleted with its node, its roles, its shares and the labels of all.
func TestMigration0046OrphanNotificationRuleLeavesNoRows(t *testing.T) {
	t.Parallel()
	const rule = "0192a1b2-0000-7000-8000-0000000000a9"
	db := mustMigrate(t, insertUsers+`
INSERT INTO public.notification_rules (id, name, rule_type, channel_id, message_template, enabled, created_by, created_at, updated_at)
	VALUES ('`+rule+`', 'r1', 'session.started', '0192a1b2-0000-7000-8000-0000000000f9', 't', true, '0192a1b2-0000-7000-8000-000000000001', now(), now());
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('notification_rule', '`+rule+`');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('notification_rule', '`+rule+`', 'k', 'v');`+goneEntityRows("notification_rule", rule))
	for _, q := range []string{
		`SELECT count(*) FROM public.notification_rules`,
		`SELECT count(*) FROM public.roles WHERE scope_type = 'notification_rule'`,
		`SELECT count(*) FROM public.entity_shares WHERE target_entity_type = 'notification_rule'`,
		`SELECT count(*) FROM public.virtual_entities WHERE entity_type IN ('notification_rule', 'role', 'entity_share')`,
		`SELECT count(*) FROM public.entity_labels WHERE entity_type IN ('notification_rule', 'role', 'entity_share')`,
	} {
		if n := count(t, db, q); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
}
