package migrate_test

import (
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// lastSessionMigration is the last migration of the session area: its tests stop there, so the migrations
// of the areas after it do not read rows seeded in the shape main had before the session area.
const lastSessionMigration = "transition_history_imports"

// migrationFiles returns the embedded migrations up to the file named NNNN_<name>.sql: before it or
// through it. The tests name a file by <name> because the numbers change when files are stacked.
func migrationFiles(t *testing.T, name string, through bool) fs.FS {
	t.Helper()
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for _, e := range entries {
		if _, rest, ok := strings.Cut(e.Name(), "_"); ok && rest == name+".sql" {
			last = e.Name()
		}
	}
	if last == "" {
		t.Fatalf("no migration named %s", name)
	}
	files := fstest.MapFS{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".sql") || e.Name() > last || (e.Name() == last && !through) {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = &fstest.MapFile{Data: data}
	}
	return files
}

// The ids of the rows of seedMainSessions.
const (
	sDomain    = "0192a1b2-0000-7000-8000-000000000203"
	sUser      = "0192a1b2-0000-7000-8000-000000000204"
	sUser2     = "0192a1b2-0000-7000-8000-000000000214"
	sProject   = "0192a1b2-0000-7000-8000-000000000205"
	sGroup     = "0192a1b2-0000-7000-8000-000000000202"
	sCPU       = "0192a1b2-0000-7000-8000-000000000201"
	sMem       = "0192a1b2-0000-7000-8000-000000000211"
	sAgent1    = "0192a1b2-0000-7000-8000-000000000206"
	sAgent2    = "0192a1b2-0000-7000-8000-000000000216"
	sImage     = "0192a1b2-0000-7000-8000-000000000207"
	sFolder    = "0192a1b2-0000-7000-8000-00000000020a"
	sFolderHex = "0192a1b200007000800000000000020a"
	sNetwork   = "0192a1b2-0000-7000-8000-00000000020b"
	sSession1  = "0192a1b2-0000-7000-8000-000000000301"
	sSession2  = "0192a1b2-0000-7000-8000-000000000302"
	sSession3  = "0192a1b2-0000-7000-8000-000000000303"
	sSession4  = "0192a1b2-0000-7000-8000-000000000304"
	sKernel1   = "0192a1b2-0000-7000-8000-000000000401"
	sKernel2   = "0192a1b2-0000-7000-8000-000000000402"
	sKernel3   = "0192a1b2-0000-7000-8000-000000000403"
	sKernel4   = "0192a1b2-0000-7000-8000-000000000404"
	sKernel5   = "0192a1b2-0000-7000-8000-000000000405"
	sSession5  = "0192a1b2-0000-7000-8000-000000000305"
	sSession6  = "0192a1b2-0000-7000-8000-000000000306"
	sDeploy    = "0192a1b2-0000-7000-8000-000000000701"
	sReplica   = "0192a1b2-0000-7000-8000-000000000702"
)

// seedMainBase is the rows the sessions need: the shapes main wrote, with the keys of the primary
// key migration.
const seedMainBase = `
INSERT INTO public.resource_slot_types (id, slot_name, slot_type) VALUES ('` + sCPU + `', 'cpu', 'count'), ('` + sMem + `', 'mem', 'bytes');
INSERT INTO public.resource_groups (id, name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_deployment_options, default_session_options)
	VALUES ('` + sGroup + `', 'rg1', 'static', '{}', 'fifo', false, '{}', '{}', '{}');
INSERT INTO public.domains (id, name, state) VALUES ('` + sDomain + `', 'd1', 'ready');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('up', 0, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0);
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
	VALUES ('` + sUser + `', 'u1', 'u1@example.com', 'active', 'd1', '` + sDomain + `', 'user', 'up', false),
		('` + sUser2 + `', 'u2', 'u2@example.com', 'active', 'd1', '` + sDomain + `', 'user', 'up', false);
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('` + sProject + `', 'p1', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '` + sDomain + `'), ('project', '` + sProject + `'), ('user', '` + sUser + `'), ('user', '` + sUser2 + `')
	ON CONFLICT DO NOTHING;
`

// seedMainSessions is a database of main with finished sessions of the shapes the conversions read.
const seedMainSessions = seedMainBase + `
INSERT INTO public.container_registries (id, url, registry_name) VALUES ('0192a1b2-0000-7000-8000-000000000208', 'http://cr', 'cr');
INSERT INTO public.images (id, name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources)
	VALUES ('` + sImage + `', 'cr/python:3.10', 'python', 'cr', '0192a1b2-0000-7000-8000-000000000208', 'x86_64', 'sha256:' || repeat('a', 64), 1, 'COMPUTE', '{}', '{}');
INSERT INTO public.agents (id, name, status, status_changed, region, scaling_group, resource_group_id, addr, version, architecture, compute_plugins, lost_at)
	VALUES ('` + sAgent1 + `', 'agent-1', 'ALIVE', '2026-01-02 00:00:00+00', 'r', 'rg1', '` + sGroup + `', 'tcp://a', '1', 'x86_64', '{}', NULL),
		('` + sAgent2 + `', 'agent-2', 'LOST', '2026-01-03 00:00:00+00', 'r', 'rg1', '` + sGroup + `', 'tcp://b', '1', 'x86_64', '{}', '2026-02-01 00:00:00+00');
INSERT INTO public.agent_resources (agent_id, agent_uuid, slot_name, capacity, prereserved, reserved, used)
	VALUES ('agent-1', '` + sAgent1 + `', 'cpu', 4, 1, 1, 1), ('agent-1', '` + sAgent1 + `', 'mem', 8, 0, 0, 0);
INSERT INTO public.vfolders (id, name, host, domain_name, quota_scope_id, ownership_type, usage_mode, cloneable, default_mount_permission, "user")
	VALUES ('` + sFolder + `', 'data', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `');
INSERT INTO public.networks (id, name, ref_name, driver, options, project, domain_name)
	VALUES ('` + sNetwork + `', 'net', 'net-ref', 'overlay', '{"mtu": 1400}', '` + sProject + `', 'd1');
INSERT INTO public.session_groups (domain_id, project_id, owner_user_id, placement_direction, placement_enforcement)
	VALUES ('` + sDomain + `', '` + sProject + `', '` + sUser + `', 'spread', 'preferred');

-- A finished session with no name, a kernel without a kernel group, an environment, a mount and a
-- network that main wrote.
INSERT INTO public.sessions (id, name, session_type, priority, job_priority, cluster_mode, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id,
		user_uuid, access_key, use_host_network, status, status_history, result, network_type, network_id, batch_timeout, created_at, terminated_at, starts_at)
	VALUES ('` + sSession1 + `', NULL, 'INTERACTIVE', 10, 3, 'MULTI_NODE', 2,
		'{"agent_selection_policy": "strict", "handler_options": {"default": {"timeout": 30, "max_retry_count": 5}, "by_handler": {"start-sessions": {"timeout": 60}, "check-precondition": {"timeout": 10}, "other-handler": {"timeout": 1}}}, "interpolation": null, "kernel_groups": [{"role": "main", "replica_count": 2}]}',
		'` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', '` + sUser + `', 'AK', false, 'TERMINATED', '{"TERMINATED": "2026-03-01T10:00:00+00:00"}', 'SUCCESS',
		'PERSISTENT', '` + sNetwork + `', 300, '2026-03-01 09:00:00+00', '2026-03-01 10:00:00+00', '2026-03-01 09:10:00+00');
INSERT INTO public.sessions (id, name, session_type, priority, cluster_mode, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, user_uuid,
		use_host_network, status, status_history, result, network_type, network_id, created_at)
	VALUES ('` + sSession2 + `', 's2', 'BATCH', 0, 'SINGLE_NODE', 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', '` + sUser + `',
		false, 'ERROR', '{"ERROR": "2026-03-02T10:00:00+00:00"}', 'UNDEFINED', 'PERSISTENT', '0192a1b2-0000-7000-8000-0000000009ff', '2026-03-02 09:00:00+00'),
		('` + sSession3 + `', 's3', 'INTERACTIVE', 0, 'SINGLE_NODE', 1, '{"handler_options": null}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', '` + sUser + `',
		true, 'CANCELLED', '{}', 'UNDEFINED', 'VOLATILE', 'vol-1', '2026-03-03 09:00:00+00'),
		('` + sSession4 + `', 's4', 'SYSTEM', 0, 'SINGLE_NODE', 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', '` + sUser2 + `',
		false, 'TERMINATED', '{}', 'FAILURE', 'VOLATILE', NULL, '2026-03-04 09:00:00+00');
UPDATE public.sessions SET terminated_at = '2026-03-04 10:00:00+00' WHERE id = '` + sSession4 + `';

INSERT INTO public.kernels (id, session_id, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname, scaling_group, resource_group_id, domain_name, group_id,
		occupied_shares, repl_in_port, repl_out_port, stdin_port, stdout_port, use_host_network, agent, user_uuid, image, image_id, architecture, startup_command, bootstrap_script,
		environ, vfolder_mounts, resource_opts, preopen_ports, internal_data, status, status_changed, status_data, result, gids, created_at, terminated_at)
	VALUES ('` + sKernel1 + `', '` + sSession1 + `', 2, 'main', 0, 0, 'main1', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, 'agent-1', '` + sUser + `',
		'cr/python:3.10', '` + sImage + `', 'x86_64', 'python run.py', 'echo hi', ARRAY['A=1', 'B=x=y', '1bad=z', 'novalue'],
		'[{"name": "data", "vfid": "user:x/` + sFolderHex + `", "vfsubpath": "sub", "host_path": "/h", "kernel_path": "/home/work/data", "mount_perm": "rw", "usage_mode": "general"},
		  {"name": "gone", "vfid": "user:x/ffffffffffffffffffffffffffffffff", "vfsubpath": ".", "host_path": "/g", "kernel_path": "/home/work/gone", "mount_perm": "ro", "usage_mode": "general"}]',
		'{"shmem": 1073741824}', ARRAY[8080, 8081], '{"sudo_session_enabled": true}', 'TERMINATED', '2026-03-01 10:00:00+00', '{"kernel": {"exit_code": 0}}', 'SUCCESS', ARRAY[100, 200],
		'2026-03-01 09:00:00+00', '2026-03-01 10:00:00+00'),
		('` + sKernel2 + `', '` + sSession1 + `', 2, 'main', 1, 1, 'main2', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, 'agent-2', '` + sUser + `',
		'cr/python:3.10', '` + sImage + `', 'x86_64', 'other', NULL, NULL, NULL, NULL, NULL, NULL, 'TERMINATED', NULL, NULL, 'SUCCESS', NULL, '2026-03-01 09:00:01+00', '2026-03-01 10:00:00+00'),
		('` + sKernel3 + `', '` + sSession2 + `', 1, 'main', 0, 0, 'main', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, NULL, '` + sUser + `',
		'cr/python:3.10', '` + sImage + `', 'x86_64', NULL, NULL, NULL, NULL, NULL, NULL, NULL, 'ERROR', NULL, '{"kernel": {"exit_code": 137}}', 'UNDEFINED', NULL, '2026-03-02 09:00:00+00', NULL),
		('` + sKernel4 + `', '` + sSession3 + `', 1, 'main', 0, 0, 'main', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, true, NULL, '` + sUser + `',
		NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 'CANCELLED', NULL, NULL, 'UNDEFINED', NULL, '2026-03-03 09:00:00+00', NULL),
		('` + sKernel5 + `', '` + sSession4 + `', 1, 'main', 0, 0, 'main', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, NULL, '` + sUser2 + `',
		NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, 'TERMINATED', NULL, NULL, 'FAILURE', NULL, '2026-03-04 09:00:00+00', '2026-03-04 10:00:00+00');
INSERT INTO public.resource_allocations (kernel_id, slot_name, requested, prereserved, reserved, used, free_at)
	VALUES ('` + sKernel1 + `', 'cpu', 2, 0, 2, 1, NULL), ('` + sKernel1 + `', 'mem', 4, 0, 4, 2, '2026-03-01 10:00:00+00');
-- Two finished sessions of one name and one user: main's partial unique index tests the upper case names.
INSERT INTO public.sessions (id, name, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid, status, created_at, terminated_at)
	VALUES ('` + sSession5 + `', 'same', 0, 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', false, '` + sUser2 + `', 'TERMINATED', '2026-03-05 09:00:00+00', '2026-03-05 10:00:00+00'),
		('` + sSession6 + `', 'same', 0, 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', false, '` + sUser2 + `', 'CANCELLED', '2026-03-06 09:00:00+00', '2026-03-06 10:00:00+00');
-- One replica that two sessions point at: the newer session keeps it.
INSERT INTO public.deployments (id, name, created_user, session_owner, domain, project, resource_group, lifecycle_stage, options)
	VALUES ('` + sDeploy + `', 'e1', '` + sUser + `', '` + sUser + `', 'd1', '` + sProject + `', 'rg1', 'created', '{}');
INSERT INTO public.replicas (id, endpoint, session_owner, domain, project, status, traffic_ratio, revision)
	VALUES ('` + sReplica + `', '` + sDeploy + `', '` + sUser + `', 'd1', '` + sProject + `', 'healthy', 1, '0192a1b2-0000-7000-8000-000000000703');
UPDATE public.sessions SET replica_id = '` + sReplica + `' WHERE id IN ('` + sSession2 + `', '` + sSession3 + `');
INSERT INTO public.session_dependencies (session_id, depends_on) VALUES ('` + sSession2 + `', '` + sSession1 + `');
INSERT INTO public.session_designated_agents (session_id, agent_uuid) VALUES ('` + sSession1 + `', '` + sAgent1 + `');
`

func migratedMainSessions(t *testing.T, seed string) *sql.DB {
	t.Helper()
	db := openFrom(t, migrationFiles(t, "unfinished_sessions", false))
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, seed); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMigration0015AnUnfinishedSessionStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := migratedMainSessions(t, seedMainBase+`
INSERT INTO public.sessions (id, name, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid, status)
	VALUES ('`+sSession1+`', 's1', 0, 1, '{}', '`+sGroup+`', 'rg1', 'd1', '`+sDomain+`', '`+sProject+`', false, '`+sUser+`', 'RUNNING');`)
	err := migrate.UpFS(t.Context(), db, migrationFiles(t, "unfinished_sessions", true))
	if err == nil {
		t.Fatal("the migration of a database with an unfinished session succeeded")
	}
	if !strings.Contains(err.Error(), sSession1) {
		t.Fatalf("error = %v, want it to name the session %s", err, sSession1)
	}
}

// scalar returns the one value the query reads as text.
func scalar(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var v sql.NullString
	if err := db.QueryRowContext(t.Context(), query).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v.String
}

// upgraded returns a database with the seed loaded in the shape before the session area and the
// migrations of the area applied, copied from a template that did both once.
func upgraded(t *testing.T, seed string) *sql.DB {
	t.Helper()
	pool := migrationtest.NewSeeded(t, migrationFiles(t, "unfinished_sessions", false), seed, migrationFiles(t, lastSessionMigration, true))
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func upgradedSessions(t *testing.T) *sql.DB {
	t.Helper()
	return upgraded(t, seedMainSessions)
}

func TestMigration0023SessionsAreConverted(t *testing.T) {
	t.Parallel()
	db := upgradedSessions(t)
	checks := map[string][2]string{
		"name of an unnamed session":                  {`SELECT name FROM public.sessions WHERE id = '` + sSession1 + `'`, sSession1},
		"session type lower":                          {`SELECT session_type FROM public.sessions WHERE id = '` + sSession1 + `'`, "interactive"},
		"cluster mode":                                {`SELECT cluster_mode FROM public.sessions WHERE id = '` + sSession1 + `'`, "multi-node"},
		"tier and priority":                           {`SELECT tier || ',' || priority FROM public.sessions WHERE id = '` + sSession1 + `'`, "10,3"},
		"agent selection policy":                      {`SELECT agent_selection_policy FROM public.sessions WHERE id = '` + sSession1 + `'`, "strict"},
		"handler options default":                     {`SELECT handler_options -> 'default' ->> 'timeout' FROM public.sessions WHERE id = '` + sSession1 + `'`, "30"},
		"handler renamed":                             {`SELECT handler_options -> 'by_handler' -> 'create' ->> 'timeout' FROM public.sessions WHERE id = '` + sSession1 + `'`, "60"},
		"handler renamed prepare":                     {`SELECT handler_options -> 'by_handler' -> 'prepare' ->> 'timeout' FROM public.sessions WHERE id = '` + sSession1 + `'`, "10"},
		"unknown handler dropped":                     {`SELECT (handler_options -> 'by_handler' ? 'other-handler')::text FROM public.sessions WHERE id = '` + sSession1 + `'`, "false"},
		"missing handler options":                     {`SELECT handler_options::text FROM public.sessions WHERE id = '` + sSession3 + `'`, "{}"},
		"default policy":                              {`SELECT agent_selection_policy FROM public.sessions WHERE id = '` + sSession2 + `'`, "preferred"},
		"use sudo from the kernels":                   {`SELECT use_sudo::text FROM public.sessions WHERE id = '` + sSession1 + `'`, "true"},
		"state of a terminated session":               {`SELECT state || ',' || desired_state || ',' || result FROM public.sessions WHERE id = '` + sSession1 + `'`, "terminated,terminated,success"},
		"state of an error session":                   {`SELECT state || ',' || result FROM public.sessions WHERE id = '` + sSession2 + `'`, "terminated,failure"},
		"state of a cancelled session":                {`SELECT state FROM public.sessions WHERE id = '` + sSession3 + `'`, "cancelled"},
		"state change from the history":               {`SELECT to_char(state_changed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') FROM public.sessions WHERE id = '` + sSession2 + `'`, "2026-03-02 10:00"},
		"terminated_at filled":                        {`SELECT (terminated_at IS NOT NULL)::text FROM public.sessions WHERE id = '` + sSession2 + `'`, "true"},
		"persistent network kept":                     {`SELECT network_id::text || ',' || network_type FROM public.sessions WHERE id = '` + sSession1 + `'`, sNetwork + ",persistent"},
		"missing network cleared":                     {`SELECT COALESCE(network_id::text, 'null') FROM public.sessions WHERE id = '` + sSession2 + `'`, "null"},
		"host network":                                {`SELECT network_type || ',' || COALESCE(network_id::text, 'null') FROM public.sessions WHERE id = '` + sSession3 + `'`, "host,null"},
		"batch timeout":                               {`SELECT batch_timeout_sec::text FROM public.sessions WHERE id = '` + sSession1 + `'`, "300"},
		"started_at":                                  {`SELECT to_char(started_at AT TIME ZONE 'UTC', 'HH24:MI') FROM public.sessions WHERE id = '` + sSession1 + `'`, "09:10"},
		"project and user":                            {`SELECT project_id::text || ',' || user_id::text FROM public.sessions WHERE id = '` + sSession1 + `'`, sProject + "," + sUser},
		"dependency kept":                             {`SELECT count(*)::text FROM public.session_dependencies WHERE session_id = '` + sSession2 + `' AND depends_on = '` + sSession1 + `'`, "1"},
		"agent relation kept":                         {`SELECT count(*)::text FROM public.session_agent_relations WHERE session_id = '` + sSession1 + `' AND agent_id = '` + sAgent1 + `'`, "1"},
		"kernel agent":                                {`SELECT agent_id::text FROM public.kernels WHERE id = '` + sKernel1 + `'`, sAgent1},
		"kernel without agent":                        {`SELECT COALESCE(agent_id::text, 'null') FROM public.kernels WHERE id = '` + sKernel3 + `'`, "null"},
		"kernel state":                                {`SELECT state || ',' || result || ',' || is_current::text FROM public.kernels WHERE id = '` + sKernel3 + `'`, "terminated,failure,true"},
		"kernel cancelled":                            {`SELECT state FROM public.kernels WHERE id = '` + sKernel4 + `'`, "cancelled"},
		"kernel exit code":                            {`SELECT exit_code::text FROM public.kernels WHERE id = '` + sKernel3 + `'`, "137"},
		"kernel supplementary gids":                   {`SELECT supplementary_gids::text FROM public.kernels WHERE id = '` + sKernel1 + `'`, "{100,200}"},
		"kernel group per role":                       {`SELECT count(*)::text FROM public.kernel_groups WHERE session_id = '` + sSession1 + `'`, "1"},
		"kernels in the group":                        {`SELECT count(DISTINCT kernel_group_id)::text FROM public.kernels WHERE session_id = '` + sSession1 + `'`, "1"},
		"group image":                                 {`SELECT image_id::text || ',' || image_name || ',' || architecture FROM public.kernel_groups WHERE session_id = '` + sSession1 + `'`, sImage + ",cr/python:3.10,x86_64"},
		"group first kernel settings":                 {`SELECT startup_command || ',' || bootstrap_script || ',' || shmem || ',' || preopen_ports::text FROM public.kernel_groups WHERE session_id = '` + sSession1 + `'`, "python run.py,echo hi,1073741824,{8080,8081}"},
		"group replica count from options":            {`SELECT replica_count::text FROM public.kernel_groups WHERE session_id = '` + sSession1 + `'`, "2"},
		"group replica count from kernels":            {`SELECT replica_count::text FROM public.kernel_groups WHERE session_id = '` + sSession2 + `'`, "1"},
		"group environ valid names only":              {`SELECT string_agg(e.key || '=' || e.value, ',' ORDER BY e.key) FROM public.kernel_group_environ e JOIN public.kernel_groups g ON g.id = e.kernel_group_id WHERE g.session_id = '` + sSession1 + `'`, "A=1,B=x=y"},
		"group slots":                                 {`SELECT string_agg(t.slot_name || '=' || s.quantity::text, ',' ORDER BY t.slot_name) FROM public.kernel_group_resource_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id JOIN public.kernel_groups g ON g.id = s.kernel_group_id WHERE g.session_id = '` + sSession1 + `'`, "cpu=2.000000,mem=4.000000"},
		"group mounts existing folder":                {`SELECT m.vfolder_id::text || ',' || m.subpath || ',' || m.mount_destination || ',' || m.mount_perm FROM public.kernel_group_vfolder_mounts m JOIN public.kernel_groups g ON g.id = m.kernel_group_id WHERE g.session_id = '` + sSession1 + `'`, sFolder + ",sub,/home/work/data,rw"},
		"group mounts missing folder left":            {`SELECT count(*)::text FROM public.kernel_group_vfolder_mounts`, "1"},
		"allocation freed":                            {`SELECT (freed_at IS NOT NULL)::text FROM public.resource_allocations a JOIN public.resource_slot_types t ON t.id = a.resource_slot_type_id WHERE a.kernel_id = '` + sKernel1 + `' AND t.slot_name = 'cpu'`, "true"},
		"allocation freed at kernel end":              {`SELECT to_char(freed_at AT TIME ZONE 'UTC', 'HH24:MI') FROM public.resource_allocations a JOIN public.resource_slot_types t ON t.id = a.resource_slot_type_id WHERE a.kernel_id = '` + sKernel1 + `' AND t.slot_name = 'cpu'`, "10:00"},
		"same name finished sessions":                 {`SELECT count(*)::text FROM public.sessions WHERE name = 'same' AND user_id = '` + sUser2 + `'`, "2"},
		"duplicate replica goes to the newer session": {`SELECT string_agg(s.name || '=' || COALESCE(s.replica_id::text, 'null'), ',' ORDER BY s.name) FROM public.sessions s WHERE s.id IN ('` + sSession2 + `', '` + sSession3 + `')`, "s2=null,s3=" + sReplica},
		"capacity recomputed":                         {`SELECT string_agg(r.prereserved::text || '/' || r.reserved::text || '/' || r.used::text, ',') FROM public.agent_resources r WHERE r.agent_id = '` + sAgent1 + `'`, "0.000000/0.000000/0.000000,0.000000/0.000000/0.000000"},
		"agent resource keeps capacity":               {`SELECT string_agg(r.capacity::text, ',' ORDER BY t.slot_name) FROM public.agent_resources r JOIN public.resource_slot_types t ON t.id = r.resource_slot_type_id WHERE r.agent_id = '` + sAgent1 + `'`, "4.000000,8.000000"},
	}
	for name, c := range checks {
		t.Run(name, func(t *testing.T) {
			if got := scalar(t, db, c[0]); got != c[1] {
				t.Fatalf("%s = %q, want %q", c[0], got, c[1])
			}
		})
	}
}

const (
	sPreset     = "0192a1b2-0000-7000-8000-000000000501"
	sChecker    = "0192a1b2-0000-7000-8000-000000000502"
	sScript     = "0192a1b2-0000-7000-8000-000000000503"
	sScript2    = "0192a1b2-0000-7000-8000-000000000504"
	sTemplate1  = "0192a1b2-0000-7000-8000-000000000601"
	sTemplate2  = "0192a1b2-0000-7000-8000-000000000602"
	sTemplate3  = "0192a1b2-0000-7000-8000-000000000603"
	sTemplate4  = "0192a1b2-0000-7000-8000-000000000604"
	sProjFolder = "0192a1b2-0000-7000-8000-000000000801"
	sProject2   = "0192a1b2-0000-7000-8000-000000000802"
	sHeldFolder = "0192a1b2-0000-7000-8000-000000000803"
)

// seedMainOthers is the rows of the other tables of the area: the keypair policies, an idle
// checker, bootstrap scripts, session templates and the system session environ.
const seedMainOthers = seedMainSessions + `
INSERT INTO public.keypair_resource_policies (name, default_for_unspecified, total_resource_slots, max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts, max_session_lifetime)
	VALUES ('kp1', 'UNLIMITED', '{}', 1, 1, 600, '{}', 3600), ('kp0', 'UNLIMITED', '{}', 1, 1, 0, '{}', 0), ('kp2', 'UNLIMITED', '{}', 1, 1, 0, '{}', 7200), ('kpinf', 'UNLIMITED', '{}', 1, 1, 2147483647, '{}', 0);
INSERT INTO public.keypairs (access_key, secret_key, is_active, is_default, "user", resource_policy)
	VALUES ('AK1', 's', false, true, '` + sUser + `', 'kp1'), ('AK2', 's', true, false, '` + sUser + `', 'kp2'), ('AK3', 's', true, true, '` + sUser2 + `', 'kpinf');
INSERT INTO public.metric_presets (id, name, metric_name, query_template) VALUES ('` + sPreset + `', 'gpu', 'gpu_util', 'q');
INSERT INTO public.idle_checkers (id, name, target_session_types, spec)
	VALUES ('` + sChecker + `', 'util', ARRAY['INTERACTIVE', 'BATCH'],
		'{"type": "utilization", "utilization": {"max_underutilized_duration_seconds": 120, "threshold": {"preset_id": "` + sPreset + `", "threshold": "0.5", "filter_labels": [{"key": "a", "value": "b"}], "group_labels": ["x"]}}}');
INSERT INTO public.idle_checker_bindings (scope_type, scope_id, idle_checker_id) VALUES ('domain', '` + sDomain + `', '` + sChecker + `'), ('keypair', '` + sUser + `', '` + sChecker + `');
INSERT INTO public.bootstrap_scripts (id, entity_type, entity_id) VALUES ('` + sScript + `', 'user', '` + sUser + `'), ('` + sScript2 + `', 'user', '0192a1b2-0000-7000-8000-0000000009aa');
INSERT INTO public.bootstrap_script_revisions (script_id, revision_number, script) VALUES ('` + sScript + `', 1, 'echo');
INSERT INTO public.user_default_bootstrap_scripts (user_id, script_id) VALUES ('` + sUser + `', '` + sScript + `');
INSERT INTO public.session_templates (id, is_active, domain_name, group_id, user_uuid, type, name, template) VALUES
	('` + sTemplate1 + `', true, 'd1', '` + sProject + `', '` + sUser + `', 'TASK', 't1', '{"api_version": "6", "kind": "task_template", "metadata": {"name": "n", "tag": "v1"},
		"spec": {"session_type": "batch", "kernel": {"image": "cr/python:3.10", "architecture": "x86_64", "environ": {"E": "1"},
			"run": {"bootstrap": "echo b", "startup_command": "run"}, "git": {"repository": "https://h/r.git", "branch": "dev", "dest_dir": "r", "commit": "abc", "credential": {"username": "u", "password": "p"}}},
			"scaling_group": "rg1", "mounts": {"data": "/home/work/d", "logs": "/home/work/d", "docs/a/../b": "docs-rel", "tmp": "", "tmp/../x": null, "shared": null, "notes/inner": null, "nope": null, "trash": null, "held": null}, "resources": {"cpu": "2", "mem": "4g", "shmem": "1g"}, "agent_list": ["agent-1", "agent-x"]}}'),
	('` + sTemplate2 + `', true, 'd1', NULL, '` + sUser + `', 'CLUSTER', NULL, '{"api_version": "6", "kind": "cluster_template", "mode": "multi-node", "metadata": {"name": "c1"},
		"spec": {"environ": {"E": "2", "F": "3"}, "mounts": {"data": null}, "nodes": [{"role": "main", "session_template": "` + sTemplate1 + `", "replicas": 1}, {"role": "sub", "session_template": "` + sTemplate1 + `", "replicas": 3}]}}'),
	('` + sTemplate3 + `', NULL, 'd1', NULL, '` + sUser2 + `', 'TASK', 't3', '{"api_version": "6", "kind": "task_template", "metadata": {"name": "n3"},
		"spec": {"kernel": {"image": "cr/missing:1", "architecture": "x86_64"}, "scaling_group": "nogroup"}}');
INSERT INTO public.vfolders (name, host, domain_name, quota_scope_id, ownership_type, usage_mode, cloneable, default_mount_permission, "user", "group", status, created_at)
	VALUES ('logs', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `', NULL, 'ready', now()),
		('docs', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `', NULL, 'ready', now()),
		('tmp', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `', NULL, 'ready', now()),
		('notes', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `', NULL, 'ready', now()),
		('trash', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000011', 'user', 'general', false, 'rw', '` + sUser + `', NULL, 'delete-complete', now()),
		('shared', 'local', 'd1', 'user:0192a1b2-0100-7000-8000-000000000012', 'user', 'general', false, 'rw', '` + sUser2 + `', NULL, 'ready', now());
INSERT INTO public.vfolders (id, name, host, domain_name, quota_scope_id, ownership_type, usage_mode, cloneable, default_mount_permission, "user", "group", status, created_at)
	VALUES ('` + sProjFolder + `', 'data', 'local', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'group', 'general', false, 'rw', NULL, '` + sProject + `', 'ready', '2020-01-01 00:00:00+00');
-- The owner is in the project, and a folder of another user is shared with the project.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
	SELECT p.id, u.id, true FROM public.virtual_entities p, public.virtual_entities u
	WHERE p.entity_type = 'project' AND p.entity_id = '` + sProject + `' AND u.entity_type = 'user' AND u.entity_id = '` + sUser + `';
-- held is in the trash of the project of the template and ready in another project of the owner.
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('` + sProject2 + `', 'p2', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('project', '` + sProject2 + `');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
	SELECT p.id, u.id, true FROM public.virtual_entities p, public.virtual_entities u
	WHERE p.entity_type = 'project' AND p.entity_id = '` + sProject2 + `' AND u.entity_type = 'user' AND u.entity_id = '` + sUser + `';
INSERT INTO public.vfolders (id, name, host, domain_name, quota_scope_id, ownership_type, usage_mode, cloneable, default_mount_permission, "user", "group", status)
	VALUES (uuid_generate_v7(), 'held', 'local', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'group', 'general', false, 'rw', NULL, '` + sProject + `', 'delete-pending'),
		('` + sHeldFolder + `', 'held', 'local', 'd1', 'project:0192a1b2-0100-7000-8000-000000000024', 'group', 'general', false, 'rw', NULL, '` + sProject2 + `', 'ready');
INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'vfolder', v.id FROM public.vfolders v WHERE v.name = 'shared';
INSERT INTO public.entity_shares (sharer_user_id, recipient_entity_type, recipient_entity_id, target_entity_type, target_entity_id, status)
	SELECT '` + sUser2 + `', 'project', '` + sProject + `', 'vfolder', v.id, 'accepted' FROM public.vfolders v WHERE v.name = 'shared';
INSERT INTO public.session_templates (id, is_active, domain_name, group_id, user_uuid, type, name, template) VALUES
	('` + sTemplate4 + `', true, 'd1', NULL, '` + sUser + `', 'TASK', 't4', '{"api_version": "6", "kind": "task_template", "metadata": {"name": "n4"},
		"spec": {"session_type": "interactive", "kernel": {"image": "cr/python:3.10", "architecture": "x86_64", "run": {"bootstrap": "ZWNo\nbyBi"}, "git": {"repository": "https://h/x.git", "commit": "c1"}}}}');
INSERT INTO public.system_session_environ (value_source, key, scope_type, scope_id, deleted_at) VALUES
	('value', 'PUB', 'public', (SELECT id FROM public.global_entities WHERE name = 'public'), NULL),
	('value', 'DOM', 'domain', '` + sDomain + `', '2026-01-01 00:00:00+00'),
	('access_key', 'AKEY', 'public', (SELECT id FROM public.global_entities WHERE name = 'public'), NULL),
	('value', 'GONE', 'project', '0192a1b2-0000-7000-8000-0000000009bb', NULL);
INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'system_session_environ', id FROM public.system_session_environ WHERE key = 'AKEY';
INSERT INTO public.roles (name, scope_type, scope_id) SELECT 'environ-role', 'system_session_environ', id FROM public.system_session_environ WHERE key = 'AKEY';
INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'role', id FROM public.roles WHERE name = 'environ-role';
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) SELECT 'role', id, 'k', 'environ-role' FROM public.roles WHERE name = 'environ-role';
`

func upgradedOthers(t *testing.T) *sql.DB {
	t.Helper()
	return upgraded(t, seedMainOthers)
}

func TestMigration0023AgentsNetworksAndSessionGroupsAreConverted(t *testing.T) {
	t.Parallel()
	db := upgradedOthers(t)
	checks := map[string][2]string{
		"agent observed state":        {`SELECT observed_state FROM public.runtime_objects WHERE target_type = 'agent' AND target_id = '` + sAgent2 + `'`, "lost"},
		"agent observed at = history": {`SELECT (ro.observed_at = h.observed_at)::text FROM public.runtime_objects ro JOIN public.runtime_observations h ON h.runtime_object_id = ro.id WHERE ro.target_type = 'agent' AND ro.target_id = '` + sAgent2 + `'`, "true"},
		"agent observation time lost": {`SELECT to_char(observed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM public.runtime_observations WHERE target_id = '` + sAgent2 + `'`, "2026-02-01"},
		"agent observation time":      {`SELECT to_char(observed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM public.runtime_observations WHERE target_id = '` + sAgent1 + `'`, "2026-01-02"},
		"agent created_at":            {`SELECT (created_at = first_contact_at)::text FROM public.agents WHERE id = '` + sAgent1 + `'`, "true"},
		"agent status columns gone":   {`SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'agents' AND column_name IN ('status', 'status_changed', 'lost_at', 'scaling_group', 'public_key')`, "0"},
		"network project":             {`SELECT project_id::text FROM public.networks WHERE id = '` + sNetwork + `'`, sProject},
		"network state":               {`SELECT state || ',' || COALESCE(desired_state, 'null') FROM public.networks WHERE id = '` + sNetwork + `'`, "ready,null"},
		"network driver options":      {`SELECT external_id || ',' || (observed ->> 'mtu') FROM public.runtime_objects WHERE target_type = 'network' AND target_id = '` + sNetwork + `'`, "net-ref,1400"},
		"network owned by project":    {`SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities s ON s.id = m.virtual_entity_id AND s.entity_type = 'project' JOIN public.virtual_entities n ON n.id = m.member_entity_id AND n.entity_type = 'network' AND n.entity_id = '` + sNetwork + `'`, "1"},
		"session group updated_at":    {`SELECT (updated_at = created_at)::text FROM public.session_groups`, "true"},
		"session group no domain":     {`SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'session_groups' AND column_name = 'domain_id'`, "0"},
	}
	for name, c := range checks {
		t.Run(name, func(t *testing.T) {
			if got := scalar(t, db, c[0]); got != c[1] {
				t.Fatalf("%s = %q, want %q", c[0], got, c[1])
			}
		})
	}
}

func TestMigration0023IdleCheckersAreConverted(t *testing.T) {
	t.Parallel()
	db := upgradedOthers(t)
	checks := map[string][2]string{
		"type and preset":                              {`SELECT type || ',' || metric_preset_id::text FROM public.idle_checkers WHERE id = '` + sChecker + `'`, "utilization," + sPreset},
		"utilization settings":                         {`SELECT settings::text FROM public.idle_checkers WHERE id = '` + sChecker + `'`, `{"threshold": "0.5", "group_labels": ["x"], "filter_labels": [{"key": "a", "value": "b"}], "max_underutilized_duration_seconds": 120}`},
		"target session types":                         {`SELECT target_session_types::text FROM public.idle_checkers WHERE id = '` + sChecker + `'`, "{interactive,batch}"},
		"binding of a scope without a node is deleted": {`SELECT count(*)::text FROM public.idle_checker_bindings WHERE idle_checker_id = '` + sChecker + `'`, "1"},
		"session lifetime checker":                     {`SELECT name || ',' || settings::text || ',' || target_session_types::text FROM public.idle_checkers WHERE name = 'migrated-session-lifetime-3600'`, `migrated-session-lifetime-3600,{"max_lifetime_seconds": 3600},{interactive,batch,system}`},
		"session lifetime linked and enabled": {`SELECT count(*)::text || ',' || bool_and(b.enabled)::text FROM public.idle_checker_bindings b JOIN public.idle_checkers c ON c.id = b.idle_checker_id
			WHERE c.type = 'session_lifetime' AND b.scope_type = 'user' AND b.scope_id = '` + sUser + `'`, "1,true"},
		"no checker for a zero lifetime":                            {`SELECT count(*)::text FROM public.idle_checkers WHERE type = 'session_lifetime'`, "2"},
		"network timeout linked disabled":                           {`SELECT c.name || ',' || b.enabled::text FROM public.idle_checker_bindings b JOIN public.idle_checkers c ON c.id = b.idle_checker_id WHERE c.type = 'network_timeout'`, "migrated-network-timeout-600,false"},
		"policies kept":                                             {`SELECT count(*)::text FROM public.keypair_resource_policies`, "4"},
		"policy of a keypair that is not the default is still read": {`SELECT count(*)::text FROM public.idle_checkers WHERE name = 'migrated-session-lifetime-7200'`, "1"},
		"binding only for the default keypair":                      {`SELECT count(*)::text FROM public.idle_checker_bindings b JOIN public.idle_checkers c ON c.id = b.idle_checker_id WHERE c.name = 'migrated-session-lifetime-7200'`, "0"},
		"default keypair that is not active counts":                 {`SELECT count(*)::text FROM public.idle_checker_bindings b JOIN public.idle_checkers c ON c.id = b.idle_checker_id WHERE c.name = 'migrated-session-lifetime-3600' AND b.scope_id = '` + sUser + `'`, "1"},
		"no timeout checker for an unlimited timeout":               {`SELECT count(*)::text FROM public.idle_checkers WHERE name = 'migrated-network-timeout-2147483647'`, "0"},
		"checker node":                    {`SELECT count(*)::text FROM public.virtual_entities WHERE entity_type = 'idle_checker'`, "4"},
		"checker owned by global":         {`SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities g ON g.id = m.virtual_entity_id AND g.entity_type = 'global' JOIN public.global_entities ge ON ge.id = g.entity_id AND ge.name = 'global' JOIN public.virtual_entities c ON c.id = m.member_entity_id AND c.entity_type = 'idle_checker' AND NOT m.capped`, "4"},
		"checker governed by global":      {`SELECT count(*)::text FROM public.scope_bindings b JOIN public.virtual_entities c ON c.id = b.virtual_entity_id AND c.entity_type = 'idle_checker' JOIN public.virtual_entities g ON g.id = b.scope_entity_id AND g.entity_type = 'global' WHERE b.permission_cap IS NULL`, "4"},
		"binding relation edge":           {`SELECT count(*)::text FROM public.scope_bindings b JOIN public.virtual_entities c ON c.id = b.virtual_entity_id AND c.entity_type = 'idle_checker' AND c.entity_id = '` + sChecker + `' JOIN public.virtual_entities d ON d.id = b.scope_entity_id AND d.entity_type = 'domain' WHERE b.permission_cap = 1`, "1"},
		"binding membership with its cap": {`SELECT count(*)::text FROM public.entity_memberships m JOIN public.entity_membership_caps c ON c.membership_id = m.id AND c.permission = 1 AND c.all_fields JOIN public.virtual_entities n ON n.id = m.virtual_entity_id AND n.entity_type = 'idle_checker' JOIN public.virtual_entities d ON d.id = m.member_entity_id AND d.entity_type = 'user' AND d.entity_id = '` + sUser + `' WHERE m.capped`, "2"},
	}
	for name, c := range checks {
		t.Run(name, func(t *testing.T) {
			if got := scalar(t, db, c[0]); got != c[1] {
				t.Fatalf("%s = %q, want %q", c[0], got, c[1])
			}
		})
	}
}

func TestMigration0023ScriptsFilesAndEnvironAreConverted(t *testing.T) {
	t.Parallel()
	db := upgradedOthers(t)
	checks := map[string][2]string{
		"script owner":              {`SELECT user_id::text FROM public.bootstrap_scripts WHERE id = '` + sScript + `'`, sUser},
		"script of a missing user":  {`SELECT count(*)::text FROM public.bootstrap_scripts`, "1"},
		"default script kept":       {`SELECT count(*)::text FROM public.user_default_bootstrap_scripts`, "1"},
		"environ scope renamed":     {`SELECT scope_type FROM public.system_session_environ WHERE key = 'PUB'`, "global"},
		"environ state ready":       {`SELECT state FROM public.system_session_environ WHERE key = 'PUB'`, "ready"},
		"environ state deleted":     {`SELECT state FROM public.system_session_environ WHERE key = 'DOM'`, "deleted"},
		"access key rows deleted":   {`SELECT count(*)::text FROM public.system_session_environ WHERE value_source = 'access_key'`, "0"},
		"role of a deleted environ": {`SELECT count(*)::text FROM public.roles WHERE name = 'environ-role'`, "0"},
		"label of a deleted role":   {`SELECT count(*)::text FROM public.entity_labels WHERE value = 'environ-role'`, "0"},
		"rows of a missing scope":   {`SELECT count(*)::text FROM public.system_session_environ`, "2"},
		"history imports table":     {`SELECT count(*)::text FROM public.transition_history_imports`, "0"},
	}
	for name, c := range checks {
		t.Run(name, func(t *testing.T) {
			if got := scalar(t, db, c[0]); got != c[1] {
				t.Fatalf("%s = %q, want %q", c[0], got, c[1])
			}
		})
	}
}

func TestMigration0023SessionTemplatesAreConverted(t *testing.T) {
	t.Parallel()
	db := upgradedOthers(t)
	group := func(template, role string) string {
		return `SELECT id FROM public.session_template_kernel_groups WHERE session_template_id = '` + template + `' AND role = '` + role + `'`
	}
	checks := map[string][2]string{
		"task template row": {`SELECT name || ',' || session_type || ',' || cluster_mode || ',' || tag || ',' || state || ',' || project_id::text FROM public.session_templates WHERE id = '` + sTemplate1 + `'`,
			"t1,batch,single-node,v1,ready," + sProject},
		"resource group by name":         {`SELECT resource_group_id::text FROM public.session_templates WHERE id = '` + sTemplate1 + `'`, sGroup},
		"cluster name from the document": {`SELECT name || ',' || cluster_mode FROM public.session_templates WHERE id = '` + sTemplate2 + `'`, "c1,multi-node"},
		"inactive template is deleted":   {`SELECT state || ',' || (deleted_at IS NOT NULL)::text FROM public.session_templates WHERE id = '` + sTemplate3 + `'`, "deleted,true"},
		"missing resource group cleared": {`SELECT COALESCE(resource_group_id::text, 'null') FROM public.session_templates WHERE id = '` + sTemplate3 + `'`, "null"},
		"task group":                     {`SELECT image_id::text || ',' || replica_count || ',' || shmem || ',' || startup_command FROM public.session_template_kernel_groups WHERE id = (` + group(sTemplate1, "main") + `)`, sImage + ",1,1073741824,run"},
		"git clone after bootstrap":      {`SELECT bootstrap_script FROM public.session_template_kernel_groups WHERE id = (` + group(sTemplate1, "main") + `)`, "echo b\nCWD=$(pwd)\ngit clone 'https://h/r.git' -b 'dev' 'r'\ncd 'r'\ngit checkout 'abc'\ncd \"$CWD\""},
		"missing image cleared":          {`SELECT count(*)::text FROM public.session_template_kernel_groups WHERE session_template_id = '` + sTemplate3 + `' AND image_id IS NULL`, "1"},
		"task slots":                     {`SELECT string_agg(t.slot_name || '=' || s.quantity::text, ',' ORDER BY t.slot_name) FROM public.session_template_kernel_group_resource_slots s JOIN public.resource_slot_types t ON t.id = s.resource_slot_type_id WHERE s.kernel_group_id = (` + group(sTemplate1, "main") + `)`, "cpu=2.000000,mem=4294967296.000000"},
		"task mounts":                    {`SELECT string_agg(m.mount_destination || ':' || m.subpath, ',' ORDER BY m.mount_destination) FROM public.session_template_kernel_group_vfolder_mounts m WHERE m.kernel_group_id = (` + group(sTemplate1, "main") + `)`, "/home/work/d:.,/home/work/docs-rel:b,/home/work/held:.,/home/work/notes:inner,/home/work/shared:.,/home/work/tmp:."},
		"project folder of the template wins over the own folder of the same name": {`SELECT m.vfolder_id::text FROM public.session_template_kernel_group_vfolder_mounts m WHERE m.mount_destination = '/home/work/d' AND m.kernel_group_id = (` + group(sTemplate1, "main") + `)`, sProjFolder},
		"ready folder wins over the trashed one of the project of the template":    {`SELECT m.vfolder_id::text FROM public.session_template_kernel_group_vfolder_mounts m WHERE m.mount_destination = '/home/work/held' AND m.kernel_group_id = (` + group(sTemplate1, "main") + `)`, sHeldFolder},
		"git commit without dest_dir and a base64 bootstrap":                       {`SELECT bootstrap_script FROM public.session_template_kernel_groups WHERE id = (` + group(sTemplate4, "main") + `)`, "echo b\nCWD=$(pwd)\ngit clone 'https://h/x.git' 'x.git'\ncd 'x.git'\ngit checkout 'c1'\ncd \"$CWD\""},
		"agent relation":             {`SELECT count(*)::text FROM public.session_template_agent_relations WHERE session_template_id = '` + sTemplate1 + `' AND agent_id = '` + sAgent1 + `'`, "1"},
		"cluster groups":             {`SELECT string_agg(role || '=' || replica_count, ',' ORDER BY role) FROM public.session_template_kernel_groups WHERE session_template_id = '` + sTemplate2 + `'`, "main=1,sub=3"},
		"cluster environ overlays":   {`SELECT string_agg(e.key || '=' || e.value, ',' ORDER BY e.key) FROM public.session_template_kernel_group_environ e WHERE e.kernel_group_id = (` + group(sTemplate2, "sub") + `)`, "E=2,F=3"},
		"cluster mount overlays":     {`SELECT m.mount_destination FROM public.session_template_kernel_group_vfolder_mounts m WHERE m.mount_destination = '/home/work/data' AND m.kernel_group_id = (` + group(sTemplate2, "main") + `)`, "/home/work/data"},
		"template owned by its user": {`SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities s ON s.id = m.virtual_entity_id AND s.entity_type = 'user' AND s.entity_id = '` + sUser + `' JOIN public.virtual_entities n ON n.id = m.member_entity_id AND n.entity_type = 'session_template' AND n.entity_id = '` + sTemplate1 + `'`, "1"},
	}
	for name, c := range checks {
		t.Run(name, func(t *testing.T) {
			if got := scalar(t, db, c[0]); got != c[1] {
				t.Fatalf("%s = %q, want %q", c[0], got, c[1])
			}
		})
	}
}

// TestMigration0023MigrationsStopOnTheirFailureConditions applies the area to a database with one row of each
// kind the migration cannot carry, and expects the message to name it.
func TestMigration0023MigrationsStopOnTheirFailureConditions(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ seed, want string }{
		"a network without a project": {`INSERT INTO public.networks (id, name, ref_name, driver, project, domain_name) VALUES ('` + sNetwork + `', 'n', 'ref-n', 'overlay', '0192a1b2-0000-7000-8000-0000000009cc', 'd1')`, sNetwork},
		"two networks of one reference": {`INSERT INTO public.networks (id, name, ref_name, driver, project, domain_name) VALUES ('` + sNetwork + `', 'n', 'same', 'overlay', '` + sProject + `', 'd1'),
			('0192a1b2-0000-7000-8000-00000000020c', 'n2', 'same', 'overlay', '` + sProject + `', 'd1')`, "same"},
		"a shared memory size that is not a number": {`INSERT INTO public.sessions (id, name, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid, status)
			VALUES ('` + sSession1 + `', 's1', 0, 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', false, '` + sUser + `', 'TERMINATED');
			INSERT INTO public.kernels (id, session_id, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname, scaling_group, resource_group_id, domain_name, group_id, occupied_shares, repl_in_port, repl_out_port, stdin_port, stdout_port, use_host_network, resource_opts, status)
			VALUES ('` + sKernel1 + `', '` + sSession1 + `', 1, 'main', 0, 0, 'main', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, '{"shmem": "big"}', 'TERMINATED')`, sKernel1},
		"a utilization checker without its preset": {`INSERT INTO public.idle_checkers (id, name, target_session_types, spec) VALUES ('` + sChecker + `', 'u', ARRAY['INTERACTIVE'],
			'{"type": "utilization", "utilization": {"max_underutilized_duration_seconds": 1, "threshold": {"preset_id": "` + sPreset + `", "threshold": "1"}}}')`, sChecker},
		"a bootstrap script of another entity": {`INSERT INTO public.bootstrap_scripts (id, entity_type, entity_id) VALUES ('` + sScript + `', 'project', '` + sProject + `')`, "bootstrap scripts"},
		"a kernel that is not finished in a finished session": {`INSERT INTO public.sessions (id, name, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid, status)
			VALUES ('` + sSession1 + `', 's1', 0, 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', false, '` + sUser + `', 'TERMINATED');
			INSERT INTO public.kernels (id, session_id, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname, scaling_group, resource_group_id, domain_name, group_id, occupied_shares, repl_in_port, repl_out_port, stdin_port, stdout_port, use_host_network, status)
			VALUES ('` + sKernel1 + `', '` + sSession1 + `', 1, 'main', 0, 0, 'main', 'rg1', '` + sGroup + `', 'd1', '` + sProject + `', '{}', 1, 2, 3, 4, false, 'RUNNING')`, "1 kernels are not finished"},
		"a batch timeout out of the range": {`INSERT INTO public.sessions (id, name, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid, status, batch_timeout)
			VALUES ('` + sSession1 + `', 'named', 0, 1, '{}', '` + sGroup + `', 'rg1', 'd1', '` + sDomain + `', '` + sProject + `', false, '` + sUser + `', 'TERMINATED', 3000000000)`, sSession1 + " (name named)"},
		"a session group of another domain than its project": {`INSERT INTO public.domains (id, name, state) VALUES ('0192a1b2-0000-7000-8000-000000000a03', 'd2', 'ready');
			INSERT INTO public.session_groups (id, domain_id, project_id, owner_user_id, placement_direction, placement_enforcement)
			VALUES ('0192a1b2-0000-7000-8000-000000000a04', '0192a1b2-0000-7000-8000-000000000a03', '` + sProject + `', '` + sUser + `', 'spread', 'preferred')`, "0192a1b2-0000-7000-8000-000000000a04"},
		"an organization relation of auto generated files": {`INSERT INTO public.auto_generated_files (id, entity_type, entity_id, path) VALUES ('0192a1b2-0000-7000-8000-000000000a05', 'domain', '` + sDomain + `', '/f');
			INSERT INTO public.organization_auto_generated_file_relations (organization_type, organization_id, file_id, path, perm)
			VALUES ('domain', '` + sDomain + `', '0192a1b2-0000-7000-8000-000000000a05', '/f', '644')`, "organization_auto_generated_file_relations has 1 rows"},
		"a template without a kernel image": {`INSERT INTO public.session_templates (id, is_active, domain_name, user_uuid, type, name, template)
			VALUES ('` + sTemplate1 + `', true, 'd1', '` + sUser + `', 'TASK', 't', '{"spec": {"kernel": {}}}')`, sTemplate1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := migratedMainSessions(t, seedMainBase+c.seed)
			err := migrate.UpFS(t.Context(), db, migrationFiles(t, lastSessionMigration, true))
			if err == nil {
				t.Fatal("the migration succeeded")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

// TestMigration0023AFreshInstallWithTheSeedsConverts applies the migrations of the session area to an empty database that the seeds
// of main were loaded into: the default keypair policy and the public system session environ.
func TestMigration0023AFreshInstallWithTheSeedsConverts(t *testing.T) {
	t.Parallel()
	db := upgraded(t, `
INSERT INTO public.keypair_resource_policies (name, default_for_unspecified, total_resource_slots, max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts, max_session_lifetime)
	VALUES ('default', 'UNLIMITED', '{}', 5, 1, 3600, '{}', 0);
INSERT INTO public.system_session_environ (value_source, key, scope_type, scope_id)
	VALUES ('session_id', 'BACKENDAI_SESSION_ID', 'public', (SELECT id FROM public.global_entities WHERE name = 'public')),
		('user_email', 'BACKENDAI_USER_EMAIL', 'public', (SELECT id FROM public.global_entities WHERE name = 'public'));`)
	for query, want := range map[string]string{
		`SELECT count(*)::text FROM public.system_session_environ WHERE scope_type = 'global' AND state = 'ready'`: "2",
		`SELECT count(*)::text FROM public.idle_checkers WHERE name = 'migrated-network-timeout-3600'`:             "1",
		`SELECT count(*)::text FROM public.idle_checker_bindings`:                                                  "0",
		`SELECT count(*)::text FROM public.sessions`:                                                               "0",
	} {
		if got := scalar(t, db, query); got != want {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}
}
