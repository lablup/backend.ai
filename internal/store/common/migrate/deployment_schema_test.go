package migrate_test

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// deploymentIDs names the rows of deploymentSeed. A placeholder {name} in a statement is its id.
func deploymentIDs() map[string]string {
	return map[string]string{
		"dom": "0192b000-0000-7000-8000-000000000001", "user": "0192b000-0000-7000-8000-000000000002",
		"project": "0192b000-0000-7000-8000-000000000003", "rg": "0192b000-0000-7000-8000-000000000004",
		"cpu": "0192b000-0000-7000-8000-000000000005", "mem": "0192b000-0000-7000-8000-000000000006",
		"reg": "0192b000-0000-7000-8000-000000000007", "img": "0192b000-0000-7000-8000-000000000008",
		"vf": "0192b000-0000-7000-8000-000000000009", "rv": "0192b000-0000-7000-8000-00000000000a",
		"rvp1": "0192b000-0000-7000-8000-00000000000b", "rvp2": "0192b000-0000-7000-8000-00000000000c",
		"drp": "0192b000-0000-7000-8000-00000000000d", "agent": "0192b000-0000-7000-8000-00000000000e",
		"missing": "0192b000-0000-7000-8000-00000000000f", "ghost": "0192b000-0000-7000-8000-000000000010",
		"cat": "9a8382a2-73df-458f-ad40-a0797a9b0909", "mp-agent": "0192b000-0000-7000-8000-000000000011",
		"mp-session": "0192b000-0000-7000-8000-000000000012", "mp-prom": "0192b000-0000-7000-8000-000000000013",
		"card": "0192b000-0000-7000-8000-000000000014", "card2": "0192b000-0000-7000-8000-000000000015",
		"sg1": "0192b000-0000-7000-8000-000000000021", "sg2": "0192b000-0000-7000-8000-000000000022",
		"sg3": "0192b000-0000-7000-8000-000000000023", "sg4": "0192b000-0000-7000-8000-000000000024",
		"s1": "0192b000-0000-7000-8000-000000000031", "s2": "0192b000-0000-7000-8000-000000000032",
		"s3": "0192b000-0000-7000-8000-000000000033", "s4": "0192b000-0000-7000-8000-000000000034",
		"e1": "0192b000-0000-7000-8000-000000000041", "e2": "0192b000-0000-7000-8000-000000000042",
		"e3": "0192b000-0000-7000-8000-000000000043", "e4": "0192b000-0000-7000-8000-000000000044",
		"e5": "0192b000-0000-7000-8000-000000000045", "e6": "0192b000-0000-7000-8000-000000000046",
		"e7": "0192b000-0000-7000-8000-000000000047", "e8": "0192b000-0000-7000-8000-000000000048",
		"r1": "0192b000-0000-7000-8000-000000000051", "r2": "0192b000-0000-7000-8000-000000000052",
		"r7": "0192b000-0000-7000-8000-000000000057", "r8": "0192b000-0000-7000-8000-000000000058",
		"g1": "0192b000-0000-7000-8000-000000000061", "g2": "0192b000-0000-7000-8000-000000000062",
		"g3": "0192b000-0000-7000-8000-000000000063", "g4": "0192b000-0000-7000-8000-000000000064",
		"ra": "0192b000-0000-7000-8000-000000000071", "rb": "0192b000-0000-7000-8000-000000000072",
		"rc": "0192b000-0000-7000-8000-000000000073", "rd": "0192b000-0000-7000-8000-000000000074",
		"re": "0192b000-0000-7000-8000-000000000075", "rf": "0192b000-0000-7000-8000-000000000076",
		"rg-": "0192b000-0000-7000-8000-000000000077", "rh": "0192b000-0000-7000-8000-000000000078",
		"ru1": "0192b000-0000-7000-8000-000000000081", "ru2": "0192b000-0000-7000-8000-000000000082",
		"ru3": "0192b000-0000-7000-8000-000000000083", "ru4": "0192b000-0000-7000-8000-000000000084",
		"ru5": "0192b000-0000-7000-8000-000000000085", "ru6": "0192b000-0000-7000-8000-000000000086",
		"ru7": "0192b000-0000-7000-8000-000000000087",
		"tok": "0192b000-0000-7000-8000-000000000091", "mp-vllm": "0192b000-0000-7000-8000-000000000016", "mp-alembic": "0192b000-0000-7000-8000-000000000017", "mp-rec": "0192b000-0000-7000-8000-000000000018", "mp-shipped": "2f0634e3-a976-4eeb-ba01-1e1829965453",
		"vcat": "8dd00ede-0381-45f5-87fd-5a28b1c3eb96",
	}
}

func withIDs(sqlText string) string {
	args := make([]string, 0, 2*len(deploymentIDs()))
	for k, v := range deploymentIDs() {
		args = append(args, "{"+k+"}", v)
	}
	return strings.NewReplacer(args...).Replace(sqlText)
}

// deploymentSeed is a database in the shape main writes, with the rows each conversion reads.
const deploymentSeed = `
INSERT INTO public.resource_slot_types (id, slot_name, slot_type) VALUES ('{cpu}', 'cpu', 'count'), ('{mem}', 'mem', 'bytes');
INSERT INTO public.resource_groups (id, name, driver, driver_opts, scheduler, use_host_network, scheduler_opts, default_deployment_options, default_session_options)
	VALUES ('{rg}', 'rg1', 'static', '{}', 'fifo', false, '{}', '{}', '{}');
INSERT INTO public.domains (id, name, state) VALUES ('{dom}', 'd1', 'ready');
INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
	VALUES ('up', 0, 0, 0, 0);
INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0);
INSERT INTO public.keypair_resource_policies (name, is_default, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
		max_containers_per_session, idle_timeout, allowed_vfolder_hosts, max_pending_session_resource_slots, max_priority,
		max_pending_session_count, max_concurrent_sftp_sessions)
	VALUES ('kp-default', true, 'UNLIMITED', '{}', 0, 3, 0, '{}', '{}', 5, 0, 1);
INSERT INTO public.users (id, username, email, status, domain_name, domain_id, role, resource_policy, sudo_session_enabled)
	VALUES ('{user}', 'u1', 'u1@example.com', 'active', 'd1', '{dom}', 'user', 'up', false);
INSERT INTO public.projects (id, name, domain_name, type, resource_policy, total_resource_slots, allowed_vfolder_hosts, dotfiles)
	VALUES ('{project}', 'p1', 'd1', 'general', 'pp', '{}', '{}', ''::bytea);
INSERT INTO public.agents (id, name, status, region, scaling_group, resource_group_id, addr, version, architecture, compute_plugins)
	VALUES ('{agent}', 'agent-1', 'ALIVE', 'r', 'rg1', '{rg}', 'tcp://a', '1', 'x86_64', '{}');
INSERT INTO public.container_registries (id, url, registry_name) VALUES ('{reg}', 'http://r', 'r');
INSERT INTO public.images (id, name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources)
	VALUES ('{img}', 'r/i:1', 'i', 'r', '{reg}', 'x86_64', 'sha256:x', 1, 'COMPUTE', '{}', '{}');
INSERT INTO public.vfolders (id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "group", cloneable)
	VALUES ('{vf}', 'proxy:vol', 'd1', 'project:0192a1b2-0100-7000-8000-000000000023', 'model', 'model', 'rw', 'group', '{project}', false);

INSERT INTO public.runtime_variants (id, name, default_model_definition) VALUES ('{rv}', 'vllm', '{}');
INSERT INTO public.runtime_variant_presets (id, runtime_variant, name, rank, preset_target, value_type, key)
	VALUES ('{rvp1}', '{rv}', 'foo', 1, 'env', 'str', 'FOO'), ('{rvp2}', '{rv}', 'bar', 2, 'args', 'flag', '--bar');
INSERT INTO public.deployment_revision_presets (id, runtime_variant, name, rank, image_id, deployment_strategy, deployment_strategy_spec, cluster_mode, resource_opts, preset_values)
	VALUES ('{drp}', '{rv}', 'p', 1, '{img}', 'BLUE_GREEN', '{"max_surge": 2}', 'MULTI_NODE',
		'[{"name": "shmem", "value": "1g"}, {"name": "shmem", "value": "2g"}, {"name": "x", "value": "y"}]',
		'[{"preset_id": "{rvp1}", "value": "a"}, {"preset_id": "{rvp1}", "value": "b"}, {"preset_id": "{missing}", "value": "c"}]');
INSERT INTO public.preset_resource_slots (preset_id, slot_name, quantity) VALUES ('{drp}', 'cpu', 2), ('{drp}', 'mem', 1024);

INSERT INTO public.prometheus_query_preset_categories (id, name) VALUES ('{cat}', 'container'), ('{vcat}', 'vllm-inference');
INSERT INTO public.metric_presets (id, name, metric_name, query_template, time_window, rank, category_id, options) VALUES
	('{mp-agent}', 'agent', 'node_cpu', 'sum by (${{group_by}})(node_cpu{${{labels}}})', NULL, 1, '{cat}',
		'{"filter_labels": ["agent_id", "user_id", "project"], "group_labels": ["agent_id"]}'),
	('{mp-vllm}', 'vllm', 'vllm:num_requests_running', 'avg(vllm:num_requests_running{${{labels}}})', NULL, 4, '{vcat}',
		'{"filter_labels": ["deployment_id", "project", "session_owner"], "group_labels": ["deployment_id", "session_owner"]}'),
	('{mp-alembic}', 'Per-Kernel Resource Metric — Instant Value (sum)', 'backendai_container_utilization', 'sum(backendai_container_utilization{${{labels}}})', NULL, 6, '{cat}',
		'{"filter_labels": ["kernel_id"], "group_labels": []}'),
	('{mp-rec}', 'recording rule', 'job:requests:rate5m', 'sum(job:requests:rate5m{${{labels}}})', NULL, 7, NULL,
		'{"filter_labels": ["project"], "group_labels": ["project"]}'),
	('{mp-shipped}', 'shipped', 'backendai_container_utilization', 'sum(backendai_container_utilization{${{labels}}})', NULL, 5, '{cat}',
		'{"filter_labels": ["kernel_id"], "group_labels": ["session_id"]}'),
	('{mp-session}', 'session', 'backendai_container_utilization', 'avg by (${{group_by}})(backendai_container_utilization{${{labels}}})', NULL, 2, NULL,
		'{"filter_labels": ["kernel_id", "session_id", "project_id"], "group_labels": ["deployment_id", "agent_id"]}'),
	('{mp-prom}', 'prom', 'backendai_inference_requests', 'sum(rate(backendai_inference_requests{${{labels}}}[${{window}}]))', '5m', 3, NULL,
		'{"filter_labels": [], "group_labels": []}');

INSERT INTO public.model_cards (id, name, vfolder, domain, project, creator, access_level)
	VALUES ('{card}', 'card', '{vf}', 'd1', '{project}', '{user}', 'Public');
INSERT INTO public.model_card_resource_requirements (model_card_id, slot_name, min_quantity) VALUES ('{card}', 'cpu', 1);

INSERT INTO public.session_groups (id, domain_id, project_id, owner_user_id, placement_direction, placement_enforcement) VALUES
	('{sg1}', '{dom}', '{project}', '{user}', 'spread', 'preferred'), ('{sg2}', '{dom}', '{project}', '{user}', 'spread', 'preferred'),
	('{sg3}', '{dom}', '{project}', '{user}', 'spread', 'preferred'), ('{sg4}', '{dom}', '{project}', '{user}', 'spread', 'preferred');
INSERT INTO public.sessions (id, status, priority, cluster_size, options, resource_group_id, scaling_group_name, domain_name, domain_id, group_id, use_host_network, user_uuid) VALUES
	('{s1}', 'TERMINATED', 0, 1, '{}', '{rg}', 'rg1', 'd1', '{dom}', '{project}', false, '{user}'),
	('{s2}', 'TERMINATED', 0, 1, '{}', '{rg}', 'rg1', 'd1', '{dom}', '{project}', false, '{user}'),
	('{s3}', 'TERMINATED', 0, 1, '{}', '{rg}', 'rg1', 'd1', '{dom}', '{project}', false, '{user}'),
	('{s4}', 'TERMINATED', 0, 1, '{}', '{rg}', 'rg1', 'd1', '{dom}', '{project}', false, '{user}');

INSERT INTO public.deployments (id, name, created_user, session_owner, domain, project, resource_group, lifecycle_stage, sub_step, options, tag, replicas, desired_replicas,
		open_to_public, destroyed_at, created_at, primary_replica_group_id, target_replica_group_id, deploying_revision_id) VALUES
	('{e1}', 'ready', '{user}', '{user}', 'd1', '{project}', 'rg1', 'ready', NULL,
		'{"handler_options": {"default": {"timeout": 3600, "max_retry_count": null}, "by_handler": {}}, "agent_selection_policy": "strict"}',
		'prod', 3, 4, NULL, NULL, '2026-01-01', '{g1}', NULL, NULL),
	('{e2}', 'rollback', '{user}', '{user}', 'd1', '{project}', 'rg1', 'deploying', 'deploying_rolling_back',
		'{"handler_options": {"default": {"timeout": null, "max_retry_count": null}}, "agent_selection_policy": "preferred"}',
		NULL, 1, 1, true, NULL, '2026-01-02', '{g2}', '{g3}', '{r2}'),
	('{e3}', 'destroyed-running', '{user}', '{user}', 'd1', '{project}', 'rg1', 'destroyed', NULL, '{}', NULL, 0, 0, false, '2026-02-01', '2026-01-03', NULL, NULL, NULL),
	('{e4}', 'destroyed-clean', '{user}', '{user}', 'd1', '{project}', 'rg1', 'destroyed', NULL, '{}', NULL, 0, 0, false, '2026-02-02', '2026-01-04', NULL, NULL, NULL),
	('{e5}', 'destroying', '{user}', '{user}', 'd1', '{project}', 'rg1', 'destroying', NULL, '{}', NULL, 0, 0, false, NULL, '2026-01-05', NULL, NULL, NULL),
	('{e6}', 'pending', '{user}', '{user}', 'd1', '{project}', 'rg1', 'pending', NULL, '{}', NULL, 0, 0, false, NULL, '2026-01-06', NULL, NULL, NULL),
	('{e7}', 'created', '{user}', '{user}', 'd1', '{project}', 'rg1', 'created', NULL, '{}', NULL, 0, 0, false, NULL, '2026-01-07', NULL, NULL, NULL),
	('{e8}', 'ghost-owner', '{ghost}', '{ghost}', 'd1', '{project}', 'rg1', 'destroyed', NULL, '{}', NULL, 0, 0, false, '2026-02-03', '2026-01-08', NULL, NULL, NULL);
INSERT INTO public.deployment_policies (endpoint, strategy, strategy_spec) VALUES ('{e1}', 'BLUE_GREEN', '{"max_surge": 3}');

INSERT INTO public.deployment_revisions (id, endpoint, revision_number, image, model, resource_group, resource_opts, cluster_mode, runtime_variant_id,
		model_mount_perm, extra_mounts, preset_values, revision_preset_id) VALUES
	('{r1}', '{e1}', 1, '{img}', '{vf}', 'rg1', '{}', 'SINGLE_NODE', '{rv}', 'rw',
		'[{"vfolder_id": "{vf}", "mount_destination": "/mnt/a", "mount_perm": "wd", "subpath": "sub"}, {"vfolder_id": "{missing}", "kernel_path": "/mnt/b"}, {"vfolder_id": "{vf}", "mount_destination": "/mnt/c"}]',
		'[{"preset_id": "{rvp1}", "value": "x"}, {"preset_id": "{rvp1}", "value": "z"}, {"preset_id": "{rvp2}", "value": "true"}, {"preset_id": "{missing}", "value": "q"}]', '{drp}'),
	('{r2}', '{e2}', 1, NULL, NULL, 'nowhere', '{}', 'MULTI_NODE', '{rv}', 'ro', '[]', '[]', NULL),
	('{r7}', '{e7}', 1, NULL, NULL, 'rg1', '{}', 'SINGLE_NODE', '{rv}', 'ro', '[]', '[]', NULL),
	('{r8}', '{e8}', 1, NULL, NULL, 'rg1', '{}', 'SINGLE_NODE', '{rv}', 'ro', '[]', '[]', NULL);
INSERT INTO public.deployment_revision_resource_slots (revision_id, slot_name, quantity) VALUES ('{r1}', 'cpu', 2), ('{r1}', 'mem', 2048);

INSERT INTO public.replica_groups (id, deployment_id, current_revision_id, target_revision_id, traffic_weight, session_group_id, lifecycle, scaling_status, rollout) VALUES
	('{g1}', '{e1}', '{r1}', NULL, 100, '{sg1}', 'stable', 'stable', '{}'),
	('{g2}', '{e2}', '{r2}', '{missing}', 60, '{sg2}', 'draining', 'stable', '{}'),
	('{g3}', '{e2}', NULL, '{r2}', 40, '{sg3}', 'rolling', 'stable', '{}'),
	('{g4}', '{e1}', NULL, NULL, 0, '{sg4}', 'failed', 'stable', '{}');

INSERT INTO public.replicas (id, endpoint, session, session_owner, domain, project, status, sub_status, traffic_status, traffic_ratio, revision, replica_group_id, created_at, updated_at) VALUES
	('{ra}', '{e1}', '{s1}', '{user}', 'd1', '{project}', 'running', NULL, 'active', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{rb}', '{e1}', NULL, '{user}', 'd1', '{project}', 'provisioning', 'warming_up', 'active', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{rc}', '{e1}', NULL, '{user}', 'd1', '{project}', 'provisioning', 'pending', 'active', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{rd}', '{e1}', '{s2}', '{user}', 'd1', '{project}', 'terminated', NULL, 'inactive', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{re}', '{e1}', '{s3}', '{user}', 'd1', '{project}', 'terminated', NULL, 'inactive', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{rf}', '{e1}', NULL, '{user}', 'd1', '{project}', 'failed_to_start', NULL, 'inactive', 1, '{r1}', NULL, '2026-01-01', '2026-01-02'),
	('{rg-}', '{e1}', '{s4}', '{user}', 'd1', '{project}', 'running', NULL, 'inactive', 1, '{missing}', NULL, '2026-01-01', '2026-01-02'),
	('{rh}', '{e3}', NULL, '{user}', 'd1', '{project}', 'running', NULL, 'active', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02'),
	('{ru1}', '{e1}', NULL, '{user}', 'd1', '{project}', 'terminating', NULL, 'inactive', 1, '{r1}', '{g1}', '2026-01-01', '2026-01-02');

INSERT INTO public.endpoint_tokens (id, token, endpoint, session_owner, domain, project) VALUES ('{tok}', 'jwt', '{e1}', '{user}', 'd1', '{project}');
INSERT INTO public.deployment_designated_agents (endpoint_id, agent_uuid) VALUES ('{e1}', '{agent}');
INSERT INTO public.endpoint_auto_scaling_rules (id, metric_source, metric_name, min_threshold, max_threshold, step_size, cooldown_seconds, endpoint, prometheus_query_preset_id) VALUES
	('{ru2}', 'KERNEL', 'cpu_util', '30', '70.5', 1, 300, '{e1}', NULL),
	('{ru3}', 'kernel', 'mem', NULL, '90', 2, 60, '{e1}', NULL),
	('{ru4}', 'kernel', 'cuda_util', '10', NULL, 1, 300, '{e1}', NULL),
	('{ru5}', 'kernel', 'net_rx', NULL, '1', 1, 300, '{e1}', NULL),
	('{ru6}', 'inference_framework', 'req', NULL, '10', 1, 300, '{e1}', NULL),
	('{ru7}', 'prometheus', 'prom', '1e1', NULL, 1, 300, '{e1}', '{mp-prom}'),
	('{ru1}', 'prometheus', 'nopreset', NULL, '5', 1, 300, '{e1}', NULL);
`

// The default presets the KERNEL rules point to.
const (
	presetCPU = "b50aa296-5077-475d-bedc-9a2933bd8678"
	presetMem = "4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be"
	presetGPU = "a970bd04-2d53-4ba0-8e9f-87ab163a4c94"
)

// lastDeploymentMigration is the last migration of the deployment area: its tests stop there.
const lastDeploymentMigration = "idle_checker_metric_presets"

// migratedDeployments is a database with deploymentSeed after the migrations of the area. The seed
// and the mutation are in the tables as the migrations before the area leave them, which are the
// tables of main for the deployment ones.
func migratedDeployments(t *testing.T, mutate string) (*sql.DB, error) {
	t.Helper()
	return migratedDeploymentsFrom(t, mutate, "metric_presets")
}

// migratedDeploymentsFrom is migratedDeployments with the seed and the mutation in the tables
// before the migration <start>: a mutation of a table that an earlier migration changes starts there.
func migratedDeploymentsFrom(t *testing.T, mutate, start string) (*sql.DB, error) {
	t.Helper()
	db := openSeeded(t, "unfinished_sessions", withIDs(deploymentSeed), start)
	ctx := t.Context()
	if mutate != "" {
		if _, err := db.ExecContext(ctx, withIDs(mutate)); err != nil {
			t.Fatalf("the mutation: %v", err)
		}
	}
	return db, upThrough(t, db, lastDeploymentMigration)
}

func mustMigrateDeployments(t *testing.T) *sql.DB {
	t.Helper()
	db, err := migratedDeployments(t, "")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func queryRows(t *testing.T, db *sql.DB, query string) [][]string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), withIDs(query))
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = "NULL"
			if v.Valid {
				row[i] = v.String
			}
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func expectRows(t *testing.T, db *sql.DB, query string, want [][]string) {
	t.Helper()
	got := queryRows(t, db, query)
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s\ngot  %v\nwant %v", query, got, want)
	}
}

func TestDeploymentSchemaAppliesOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := openThrough(t, lastDeploymentMigration)
	expectRows(t, db, `SELECT count(*)::text FROM public.metric_presets WHERE id IN ('`+presetCPU+`', '`+presetMem+`', '`+presetGPU+`')`, [][]string{{"3"}})
}

func TestMetricPresetsKeepTheirRowsAndRenameTheLabels(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT name, target_type, array_to_string(filter_labels, ','), array_to_string(group_labels, ',')
		FROM public.metric_presets WHERE id IN ('{mp-agent}', '{mp-session}', '{mp-prom}') ORDER BY rank`, [][]string{
		{"agent", "agent", "backendai_agent_id,backendai_user_id,project", "backendai_agent_id"},
		{"session", "session", "backendai_kernel_id,backendai_session_id,backendai_project_id", "backendai_deployment_id,backendai_agent_id"},
		{"prom", "session", "", ""},
	})
	// A model service preset takes the labels project and session_owner by their new names.
	expectRows(t, db, `SELECT target_type, array_to_string(filter_labels, ','), array_to_string(group_labels, ',') FROM public.metric_presets WHERE id = '{mp-vllm}'`, [][]string{
		{"session", "backendai_deployment_id,backendai_project_id,backendai_user_id", "backendai_deployment_id,backendai_user_id"},
	})
	// A recording rule with a colon in its name and no other sign of a model service keeps its labels.
	expectRows(t, db, `SELECT array_to_string(filter_labels, ','), array_to_string(group_labels, ',') FROM public.metric_presets WHERE id = '{mp-rec}'`, [][]string{{"project", "project"}})
	// Two presets main added without an id are found by their name, metric and category.
	expectRows(t, db, `SELECT array_to_string(filter_labels, ',') FROM public.metric_presets WHERE id = '{mp-alembic}'`, [][]string{{"backendai_kernel_id,backendai_resource_group_id"}})
	// A preset main ships gets the labels of the resource group and the kernel, once.
	expectRows(t, db, `SELECT array_to_string(filter_labels, ','), array_to_string(group_labels, ',') FROM public.metric_presets WHERE id = '{mp-shipped}'`, [][]string{
		{"backendai_kernel_id,backendai_resource_group_id", "backendai_session_id,backendai_resource_group_id,backendai_kernel_id"},
	})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'metric_presets' AND column_name = 'options'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT name FROM public.metric_preset_categories WHERE id = '{cat}'`, [][]string{{"container"}})
	expectRows(t, db, `SELECT category_id::text FROM public.metric_presets WHERE id = '{mp-agent}'`, [][]string{{deploymentIDs()["cat"]}})
	expectRows(t, db, `SELECT conname FROM pg_constraint WHERE conrelid = 'public.metric_presets'::regclass AND contype = 'f'`,
		[][]string{{"fk_metric_presets_category_id_metric_preset_categories"}})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.tables WHERE table_name = 'prometheus_query_preset_categories'`, [][]string{{"0"}})
}

func TestMetricPresetsAddTheThreeDeploymentPresets(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT id::text, target_type, metric_name, query_template, category_id::text, array_length(filter_labels, 1)::text
		FROM public.metric_presets WHERE id IN ('`+presetCPU+`', '`+presetMem+`', '`+presetGPU+`') ORDER BY rank`, [][]string{
		{presetCPU, "session", "backendai_container_utilization", `avg(backendai_container_utilization{${{labels}},container_metric_name="cpu_util",value_type="pct"})`, deploymentIDs()["cat"], "NULL"},
		{presetMem, "session", "backendai_container_utilization", `avg(backendai_container_utilization{${{labels}},container_metric_name="mem",value_type="pct"})`, deploymentIDs()["cat"], "NULL"},
		{presetGPU, "session", "backendai_container_utilization", `avg(backendai_container_utilization{${{labels}},container_metric_name="cuda_util",value_type="pct"})`, deploymentIDs()["cat"], "NULL"},
	})
	// The graph of the presets: the node, the self own and govern rows, and the public scope.
	expectRows(t, db, `SELECT count(*)::text FROM public.virtual_entities WHERE entity_type = 'metric_preset' AND entity_id IN ('`+presetCPU+`', '`+presetMem+`', '`+presetGPU+`')`, [][]string{{"3"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.member_entity_id
		WHERE v.entity_type = 'metric_preset' AND v.entity_id = '`+presetCPU+`'`, [][]string{{"2"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.scope_bindings b JOIN public.virtual_entities v ON v.id = b.virtual_entity_id
		WHERE v.entity_type = 'metric_preset' AND v.entity_id = '`+presetCPU+`'`, [][]string{{"2"}})
}

func TestMetricPresetTypeValuesMoveInTheGraphAndThePermissions(t *testing.T) {
	t.Parallel()
	db, err := migratedDeployments(t, `
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('prometheus_query_preset', '{mp-agent}'), ('prometheus_query_preset_category', '{cat}');
INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192b000-0000-7000-8000-0000000000a1', 'rp', 'domain');
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
	('0192b000-0000-7000-8000-0000000000a1', 'prometheus_query_preset', 1),
	('0192b000-0000-7000-8000-0000000000a1', 'prometheus_query_preset_category', 1);
INSERT INTO public.audit_logs (entity_type, operation, entity_id, action_name, action_id, description, status) VALUES ('prometheus_query_preset', 'read', '{ghost}', 'a', '{ghost}', 'd', 'success');
`)
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT entity_type FROM public.virtual_entities WHERE entity_id IN ('{mp-agent}', '{cat}') ORDER BY entity_type`,
		[][]string{{"metric_preset"}, {"metric_preset_category"}})
	expectRows(t, db, `SELECT entity_type FROM public.role_permission_presets ORDER BY entity_type`, [][]string{{"metric_preset"}, {"metric_preset_category"}})
	expectRows(t, db, `SELECT entity_type FROM public.audit_logs`, [][]string{{"prometheus_query_preset"}})
}

func TestMetricPresetFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"options that are not label lists": {`UPDATE public.metric_presets SET options = '{"filter_labels": [1], "group_labels": []}' WHERE id = '{mp-agent}'`,
			"string arrays filter_labels and group_labels: {mp-agent}"},
		"an old label in the template": {`UPDATE public.metric_presets SET query_template = 'x{session_id="a"}' WHERE id = '{mp-prom}'`, "names an old label"},
		"the old label project in a model service template": {`UPDATE public.metric_presets SET query_template = 'x{project="a"}' WHERE id = '{mp-vllm}'`,
			"names the old label project: {mp-vllm}"},
		"an old placeholder": {`UPDATE public.metric_presets SET query_template = 'x{{labels}}' WHERE id = '{mp-prom}'`, "old placeholder"},
		"a negative rank":    {`UPDATE public.metric_presets SET rank = -1 WHERE id = '{mp-prom}'`, "negative rank"},
	}
	runFailures(t, cases)
}

func runFailures(t *testing.T, cases map[string]struct{ mutation, want string }) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			db, err := migratedDeployments(t, c.mutation)
			if err == nil {
				t.Fatal("the migration succeeded")
			}
			fragment, id, hasID := strings.Cut(c.want, ": ")
			for _, want := range []string{fragment, id} {
				if want = withIDs(want); !strings.Contains(err.Error(), want) && (want == fragment || hasID) {
					t.Fatalf("error %q does not contain %q", err, want)
				}
			}
			// Nothing of the failed migration stays.
			expectRows(t, db, `SELECT count(*)::text FROM information_schema.tables WHERE table_name = 'deployment_access_tokens'`, [][]string{{"0"}})
		})
	}
}

func TestRuntimeVariantPresetsGetTheirForeignKeyAndChecks(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT runtime_variant_id::text FROM public.runtime_variant_presets ORDER BY rank`, [][]string{{deploymentIDs()["rv"]}, {deploymentIDs()["rv"]}})
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ('{rv}', 'bad', 3, 'env', 'flag', 'K')`)); err == nil {
		t.Fatal("a flag on env was accepted")
	}
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ('{missing}', 'bad', 3, 'env', 'str', 'K')`)); err == nil {
		t.Fatal("a runtime variant that does not exist was accepted")
	}
	// The preset of a runtime variant goes with the variant.
	if _, err := db.ExecContext(t.Context(), withIDs(`DELETE FROM public.deployments; DELETE FROM public.deployment_revision_presets; DELETE FROM public.runtime_variants WHERE id = '{rv}'`)); err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT count(*)::text FROM public.runtime_variant_presets`, [][]string{{"0"}})
}

func TestRuntimeVariantPresetsDropThePresetsOfAMissingVariant(t *testing.T) {
	t.Parallel()
	db, err := migratedDeployments(t, `ALTER TABLE public.runtime_variant_presets DROP CONSTRAINT IF EXISTS fk_runtime_variant_presets_runtime_variant;
INSERT INTO public.runtime_variant_presets (id, runtime_variant, name, rank, preset_target, value_type, key) VALUES ('{ghost}', '{missing}', 'orphan', 9, 'env', 'str', 'K')`)
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT count(*)::text FROM public.runtime_variant_presets WHERE id = '{ghost}'`, [][]string{{"0"}})
}

func TestRuntimeVariantPresetFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a preset_target other than env and args": {`UPDATE public.runtime_variant_presets SET preset_target = 'x' WHERE id = '{rvp1}'`, "preset_target other than env and args: {rvp1}"},
		"a value_type outside the five":           {`UPDATE public.runtime_variant_presets SET value_type = 'x' WHERE id = '{rvp1}'`, "value_type other than"},
		"a flag that is not args":                 {`UPDATE public.runtime_variant_presets SET value_type = 'flag' WHERE id = '{rvp1}'`, "flag that are not of the preset_target args: {rvp1}"},
	}
	runFailures(t, cases)
}

func TestDeploymentRevisionPresetConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT strategy, strategy_settings::text, cluster_mode, resource_opts::text, image_id::text, runtime_variant_id::text
		FROM public.deployment_revision_presets WHERE id = '{drp}'`, [][]string{
		{"blue_green", `{"max_surge": 2}`, "multi-node", `{"x": "y", "shmem": "2g"}`, deploymentIDs()["img"], deploymentIDs()["rv"]},
	})
	// The preset values: the later of two entries of one preset stays, an entry of a preset that does not exist is not moved.
	expectRows(t, db, `SELECT runtime_variant_preset_id::text, value FROM public.deployment_revision_preset_values WHERE deployment_revision_preset_id = '{drp}'`,
		[][]string{{deploymentIDs()["rvp1"], "b"}})
	expectRows(t, db, `SELECT s.resource_slot_type_id::text, trim_scale(s.quantity)::text FROM public.deployment_revision_preset_resource_slots s
		WHERE s.deployment_revision_preset_id = '{drp}' ORDER BY s.quantity`, [][]string{{deploymentIDs()["cpu"], "2"}, {deploymentIDs()["mem"], "1024"}})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'deployment_revision_presets' AND column_name IN ('preset_values', 'runtime_variant', 'deployment_strategy')`, [][]string{{"0"}})
}

func TestDeploymentRevisionPresetsDropThePresetsOfAMissingVariant(t *testing.T) {
	t.Parallel()
	db, err := migratedDeployments(t, `INSERT INTO public.deployment_revision_presets (id, runtime_variant, name, rank, image_id) VALUES ('{ghost}', '{missing}', 'orphan', 9, '{img}')`)
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT count(*)::text FROM public.deployment_revision_presets WHERE id = '{ghost}'`, [][]string{{"0"}})
}

func TestDeploymentRevisionPresetFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"an image that does not exist": {`ALTER TABLE public.deployment_revision_presets DROP CONSTRAINT IF EXISTS fk_deployment_revision_presets_image;
			INSERT INTO public.deployment_revision_presets (id, runtime_variant, name, rank, image_id) VALUES ('{ghost}', '{rv}', 'noimage', 9, '{missing}')`,
			"an image that does not exist: {ghost}"},
		"a cluster_mode of no kind":         {`UPDATE public.deployment_revision_presets SET cluster_mode = 'ring' WHERE id = '{drp}'`, "cluster_mode is not single-node or multi-node: {drp}"},
		"resource_opts that are not a list": {`UPDATE public.deployment_revision_presets SET resource_opts = '[1]' WHERE id = '{drp}'`, "resource_opts are not a list of {name, value}: {drp}"},
		"a replica_count under 0":           {`UPDATE public.deployment_revision_presets SET replica_count = -1 WHERE id = '{drp}'`, "replica_count under 0"},
		"a strategy spec that is a list":    {`UPDATE public.deployment_revision_presets SET deployment_strategy_spec = '[]' WHERE id = '{drp}'`, "deployment_strategy_spec is not an object"},
		"a slot quantity of 0":              {`UPDATE public.preset_resource_slots SET quantity = 0 WHERE slot_name = 'cpu'`, "quantity of 0 or less"},
	}
	runFailures(t, cases)
}

func TestModelCardConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT project_id::text, vfolder_id::text, creator_id::text, access_level FROM public.model_cards WHERE id = '{card}'`,
		[][]string{{deploymentIDs()["project"], deploymentIDs()["vf"], deploymentIDs()["user"], "public"}})
	expectRows(t, db, `SELECT resource_slot_type_id::text, trim_scale(min_quantity)::text FROM public.model_card_resource_requirements WHERE model_card_id = '{card}'`,
		[][]string{{deploymentIDs()["cpu"], "1"}})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'model_cards' AND column_name IN ('domain', 'project', 'vfolder', 'creator')`, [][]string{{"0"}})
	// The user that created the card may go; the card stays.
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			SELECT '{ghost}', 'u2', 'u2@example.com', domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id FROM public.users WHERE id = '{user}';
		UPDATE public.model_cards SET creator_id = '{ghost}' WHERE id = '{card}';
		DELETE FROM public.users WHERE id = '{ghost}'`)); err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT creator_id::text FROM public.model_cards WHERE id = '{card}'`, [][]string{{"NULL"}})
	// A name is unique in a project.
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.model_cards (id, name, vfolder_id, project_id) VALUES ('{card2}', 'card', '{vf}', '{project}')`)); err == nil {
		t.Fatal("a second card of the same name in the project was accepted")
	}
}

func TestModelCardFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a domain that is not the domain of the project": {`INSERT INTO public.domains (id, name, state) VALUES ('{ghost}', 'd2', 'ready'); UPDATE public.model_cards SET domain = 'd2' WHERE id = '{card}'`,
			"whose domain is not the domain of their project: {card}"},
		"an access_level of no kind": {`UPDATE public.model_cards SET access_level = 'private' WHERE id = '{card}'`, "access_level is not public or internal: {card}"},
		"a negative min_quantity":    {`UPDATE public.model_card_resource_requirements SET min_quantity = -1`, "negative min_quantity"},
	}
	runFailures(t, cases)
}

func TestDeploymentStates(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT name, state, desired_state, terminated_at IS NOT NULL, CASE WHEN state = 'terminated' THEN state_changed_at::date::text ELSE (state_changed_at > pg_catalog.now() - interval '1 hour')::text END
		FROM public.deployments ORDER BY created_at`, [][]string{
		{"ready", "ready", "ready", "false", "true"},
		{"rollback", "rolling_back", "ready", "false", "true"},
		{"destroyed-running", "terminating", "terminated", "false", "true"},
		{"destroyed-clean", "terminated", "terminated", "true", "2026-02-02"},
		{"destroying", "terminating", "terminated", "false", "true"},
		{"pending", "pending", "ready", "false", "true"},
		{"created", "ready", "ready", "false", "true"},
	})
	// A destroyed deployment of a user that does not exist is deleted with its revisions.
	expectRows(t, db, `SELECT count(*)::text FROM public.deployments WHERE id = '{e8}'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.deployment_revisions WHERE id = '{r8}'`, [][]string{{"0"}})
}

func TestDeploymentConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT domain_id::text, project_id::text, resource_group_id::text, creator_id::text, owner_id::text, tags::text, open_to_public::text,
			strategy, strategy_settings::text, deploying_timeout_seconds::text, agent_selection_policy, replica_count::text, desired_replica_count::text,
			primary_replica_group_id::text, target_replica_group_id::text, target_revision_id::text, revision_history_limit::text
		FROM public.deployments WHERE id = '{e1}'`, [][]string{{
		deploymentIDs()["dom"], deploymentIDs()["project"], deploymentIDs()["rg"], deploymentIDs()["user"], deploymentIDs()["user"], "{prod}", "false",
		"blue_green", `{"max_surge": 3}`, "3600", "strict", "3", "4", deploymentIDs()["g1"], "NULL", "NULL", "10",
	}})
	// The deployment of a rollback targets the revision that deploys, and a null timeout keeps the default.
	expectRows(t, db, `SELECT target_revision_id::text, deploying_timeout_seconds::text, strategy, strategy_settings::text, tags::text, target_replica_group_id::text
		FROM public.deployments WHERE id = '{e2}'`, [][]string{{deploymentIDs()["r2"], "7200", "rolling", "{}", "{}", deploymentIDs()["g3"]}})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.tables WHERE table_name IN ('deployment_policies', 'deployment_auto_scaling_policies', 'endpoint_tokens')`, [][]string{{"0"}})
}

func TestDeploymentFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a lifecycle_stage of no kind": {`UPDATE public.deployments SET lifecycle_stage = 'weird' WHERE id = '{e1}'`, "lifecycle_stage that has no state: {e1}"},
		"an owner that does not exist on a live deployment": {`UPDATE public.deployments SET session_owner = '{ghost}' WHERE id = '{e1}'`,
			"session_owner is not a user: {e1}"},
		"a negative replicas":                  {`UPDATE public.deployments SET replicas = -1 WHERE id = '{e1}'`, "negative replicas"},
		"an agent_selection_policy of no kind": {`UPDATE public.deployments SET options = '{"agent_selection_policy": "any"}' WHERE id = '{e1}'`, "agent_selection_policy of strict or preferred"},
		"a timeout under 1":                    {`UPDATE public.deployments SET options = '{"handler_options": {"default": {"timeout": 0}}}' WHERE id = '{e1}'`, "timeout over 0"},
		"a strategy_spec that is a list":       {`UPDATE public.deployment_policies SET strategy_spec = '[]'`, "strategy_spec is not an object"},
		"a domain that does not exist": {`ALTER TABLE public.deployments DROP CONSTRAINT fk_deployments_domain_domains; UPDATE public.deployments SET domain = 'nodomain' WHERE id = '{e1}'`,
			"domain_id"},
		"two deployments of one primary group": {`UPDATE public.deployments SET primary_replica_group_id = '{g1}' WHERE id = '{e6}'`, "primary or target group of two deployments: {g1}"},
	}
	runFailures(t, cases)
}

func TestReplicaGroupConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT id::text, state, current_revision_id::text, target_revision_id::text, traffic_weight_changed_at::text
		FROM public.replica_groups ORDER BY id`, [][]string{
		{deploymentIDs()["g1"], "ready", deploymentIDs()["r1"], "NULL", "NULL"},
		{deploymentIDs()["g2"], "terminating", deploymentIDs()["r2"], "NULL", "NULL"},
		{deploymentIDs()["g3"], "deploying", "NULL", deploymentIDs()["r2"], "NULL"},
		{deploymentIDs()["g4"], "terminating", "NULL", "NULL", "NULL"},
	})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'replica_groups' AND column_name IN ('lifecycle', 'scaling_status', 'rollout')`, [][]string{{"0"}})
}

func TestReplicaGroupFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a lifecycle of no kind":        {`UPDATE public.replica_groups SET lifecycle = 'weird' WHERE id = '{g1}'`, "replica groups with a lifecycle that has no state: {g1}"},
		"a traffic_weight over 100":     {`UPDATE public.replica_groups SET traffic_weight = 101 WHERE id = '{g1}'`, "traffic_weight outside 0 to 100"},
		"a session group of two groups": {`UPDATE public.replica_groups SET session_group_id = '{sg1}' WHERE id = '{g4}'`, "share a session group: {g1}"},
	}
	runFailures(t, cases)
}

func TestReplicaConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT id::text, state, traffic, replica_group_id::text, revision_id::text FROM public.replicas ORDER BY id`, [][]string{
		{deploymentIDs()["ra"], "running", "active", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		{deploymentIDs()["rb"], "running", "inactive", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		{deploymentIDs()["rc"], "creating", "inactive", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		{deploymentIDs()["rd"], "terminated", "inactive", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		{deploymentIDs()["re"], "terminated", "inactive", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		// The finished replica without a replica group is deleted: the id of {rf} is not here.
		{deploymentIDs()["rg-"], "running", "inactive", deploymentIDs()["g1"], "NULL"},
		{deploymentIDs()["rh"], "running", "active", deploymentIDs()["g1"], deploymentIDs()["r1"]},
		{deploymentIDs()["ru1"], "terminating", "inactive", deploymentIDs()["g1"], deploymentIDs()["r1"]},
	})
	// state_changed_at is the update time.
	expectRows(t, db, `SELECT id::text, CASE WHEN state = 'terminated' THEN state_changed_at::date::text ELSE (state_changed_at > pg_catalog.now() - interval '1 hour')::text END
		FROM public.replicas WHERE id IN ('{ra}', '{re}') ORDER BY id`, [][]string{{deploymentIDs()["ra"], "true"}, {deploymentIDs()["re"], "2026-01-02"}})
	// Only a running replica carries traffic.
	if _, err := db.ExecContext(t.Context(), withIDs(`UPDATE public.replicas SET traffic = 'active' WHERE id = '{rc}'`)); err == nil {
		t.Fatal("traffic on a creating replica was accepted")
	}
}

func TestReplicaFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a status of no kind":         {`UPDATE public.replicas SET status = 'weird' WHERE id = '{ra}'`, "replicas with a status that has no state"},
		"a traffic_status of no kind": {`UPDATE public.replicas SET traffic_status = 'half' WHERE id = '{ra}'`, "traffic_status other than active and inactive"},
		"an unfinished replica without a group of a deployment without a primary group": {`UPDATE public.deployments SET primary_replica_group_id = NULL WHERE id = '{e1}'`,
			"whose deployment has no primary replica group: {rg-}"},
	}
	runFailures(t, cases)
}

func TestDeploymentRevisionConversions(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT deployment_id::text, image_id::text, model_vfolder_id::text, model_mount_permission, cluster_mode, resource_group_id::text, model_definition_override::text
		FROM public.deployment_revisions WHERE id = '{r1}'`, [][]string{{deploymentIDs()["e1"], deploymentIDs()["img"], deploymentIDs()["vf"], "rw", "single-node", deploymentIDs()["rg"], "NULL"}})
	// A resource group that does not exist leaves NULL.
	expectRows(t, db, `SELECT cluster_mode, resource_group_id::text FROM public.deployment_revisions WHERE id = '{r2}'`, [][]string{{"multi-node", "NULL"}})
	// The mounts, in order; the vfolder that does not exist is NULL; a mount without a permission is read only.
	expectRows(t, db, `SELECT vfolder_id::text, mount_destination, mount_permission, subpath FROM public.deployment_revision_mounts
		WHERE deployment_revision_id = '{r1}' ORDER BY mount_destination`, [][]string{
		{deploymentIDs()["vf"], "/mnt/a", "wd", "sub"},
		{"NULL", "/mnt/b", "ro", "NULL"},
		{deploymentIDs()["vf"], "/mnt/c", "rw", "NULL"},
	})
	// The preset values: key, target and type come from the preset, the later of two values stays, the missing preset is not moved.
	expectRows(t, db, `SELECT runtime_variant_preset_id::text, preset_target, value_type, key, value FROM public.deployment_revision_runtime_variant_preset_values
		WHERE deployment_revision_id = '{r1}' ORDER BY key`, [][]string{
		{deploymentIDs()["rvp2"], "args", "flag", "--bar", "true"},
		{deploymentIDs()["rvp1"], "env", "str", "FOO", "z"},
	})
	expectRows(t, db, `SELECT resource_slot_type_id::text, trim_scale(quantity)::text FROM public.deployment_revision_resource_slots WHERE deployment_revision_id = '{r1}' ORDER BY quantity`,
		[][]string{{deploymentIDs()["cpu"], "2"}, {deploymentIDs()["mem"], "2048"}})
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'deployment_revisions' AND column_name IN ('extra_mounts', 'preset_values', 'resource_group', 'endpoint', 'image', 'model')`, [][]string{{"0"}})
}

func TestDeploymentRevisionFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a cluster_mode of no kind":         {`UPDATE public.deployment_revisions SET cluster_mode = 'ring' WHERE id = '{r1}'`, "revisions whose cluster_mode is not single-node or multi-node: {r1}"},
		"a revision_number of 0":            {`UPDATE public.deployment_revisions SET revision_number = 0 WHERE id = '{r1}'`, "model_mount_perm other than ro, rw and wd: {r1}"},
		"a model_mount_perm of no kind":     {`UPDATE public.deployment_revisions SET model_mount_perm = 'x' WHERE id = '{r1}'`, "model_mount_perm other than ro, rw and wd: {r1}"},
		"a mount_perm of no kind":           {`UPDATE public.deployment_revisions SET extra_mounts = '[{"vfolder_id": "{vf}", "mount_perm": "x"}]' WHERE id = '{r1}'`, "mount_perm of ro, rw or wd: {r1}"},
		"preset_values that are not a list": {`UPDATE public.deployment_revisions SET preset_values = '{}' WHERE id = '{r1}'`, "preset_values are not a list: {r1}"},
	}
	runFailures(t, cases)
}

// The token of the seed is not a JWT: nothing of it moves.
func TestAccessTokensTakeHashes(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT count(*)::text FROM public.deployment_access_tokens`, [][]string{{"0"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.v1_access_token_hashes`, [][]string{{"0"}})
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.deployment_access_tokens (deployment_id, token_hash) VALUES ('{e1}', decode(repeat('01', 32), 'hex')), ('{e1}', decode(repeat('02', 32), 'hex'))`)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.deployment_access_tokens (deployment_id, token_hash) VALUES ('{e1}', '\x01')`)); err == nil {
		t.Fatal("a token hash of 1 byte was accepted")
	}
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.deployment_access_tokens (deployment_id, token_hash) VALUES ('{e1}', decode(repeat('01', 32), 'hex'))`)); err == nil {
		t.Fatal("a token hash was accepted twice")
	}
}

// The Expected Behavior of the issue: a KERNEL rule on CPU and a PROMETHEUS rule point to the default CPU preset.
func TestAutoScalingRulesPointToThePresets(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT id::text, metric_preset_id::text, min_threshold::text, max_threshold::text FROM public.deployment_auto_scaling_rules ORDER BY id`, [][]string{
		{deploymentIDs()["ru2"], presetCPU, "30", "70.5"},
		{deploymentIDs()["ru3"], presetMem, "NULL", "90"},
		{deploymentIDs()["ru4"], presetGPU, "10", "NULL"},
		{deploymentIDs()["ru7"], deploymentIDs()["mp-prom"], "10", "NULL"},
	})
	// The rules that are not moved: a KERNEL rule of another metric, an inference framework rule, a PROMETHEUS rule without a preset.
	expectRows(t, db, `SELECT count(*)::text FROM public.deployment_auto_scaling_rules WHERE id IN ('{ru1}', '{ru5}', '{ru6}')`, [][]string{{"0"}})
}

func TestAutoScalingRuleFailures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ mutation, want string }{
		"a threshold that is not a number": {`UPDATE public.endpoint_auto_scaling_rules SET max_threshold = 'high' WHERE id = '{ru2}'`, "threshold is not a number: {ru2}"},
		"a rule without a threshold":       {`UPDATE public.endpoint_auto_scaling_rules SET min_threshold = NULL, max_threshold = NULL WHERE id = '{ru2}'`, "without a threshold or with a step_size under 1: {ru2}"},
		"a step_size of 0":                 {`UPDATE public.endpoint_auto_scaling_rules SET step_size = 0 WHERE id = '{ru3}'`, "auto scaling rules without a threshold or with a step_size under 1: {ru3}"},
	}
	runFailures(t, cases)
}

func TestAgentDeploymentRelations(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT agent_id::text, deployment_id::text FROM public.agent_deployment_relations`, [][]string{{deploymentIDs()["agent"], deploymentIDs()["e1"]}})
	if _, err := db.ExecContext(t.Context(), withIDs(`INSERT INTO public.agent_deployment_relations (agent_id, deployment_id) VALUES ('{agent}', '{e1}')`)); err == nil {
		t.Fatal("the same agent was designated twice")
	}
}

func TestDeploymentCascadeAndTheCircularReferences(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	// A deployment goes with its replica groups, revisions and replicas in one statement, though they refer to each other.
	if _, err := db.ExecContext(t.Context(), withIDs(`DELETE FROM public.deployments WHERE id = '{e1}'`)); err != nil {
		t.Fatalf("deleting a deployment: %v", err)
	}
	expectRows(t, db, `SELECT count(*)::text FROM public.replicas WHERE deployment_id = '{e1}'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.replica_groups WHERE deployment_id = '{e1}'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.deployment_revisions WHERE deployment_id = '{e1}'`, [][]string{{"0"}})
}

func TestDeploymentSchemaConstraintsAndIndexes(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	// Every table of the deployment area has the constraints and indexes of the schema.
	for table, names := range map[string][]string{
		"deployments": {"ck_deployments_state", "ck_deployments_terminated_at", "uq_deployments_primary_replica_group_id", "uq_deployments_target_replica_group_id",
			"ck_deployments_strategy_settings_object", "ck_deployments_strategy_settings_size", "fk_deployments_target_revision_id_deployment_revisions"},
		"replica_groups":                {"ck_replica_groups_state", "uq_replica_groups_session_group_id", "ck_replica_groups_traffic_weight", "fk_replica_groups_current_revision_id_deployment_revisions"},
		"replicas":                      {"ck_replicas_state", "ck_replicas_traffic", "ck_replicas_traffic_running", "fk_replicas_revision_id_deployment_revisions"},
		"deployment_revisions":          {"ck_deployment_revisions_cluster_mode", "ck_deployment_revisions_model_mount_permission", "uq_deployment_revisions_deployment_id_revision_number"},
		"deployment_auto_scaling_rules": {"ck_deployment_auto_scaling_rules_step_size", "ck_deployment_auto_scaling_rules_cooldown_seconds", "ck_deployment_auto_scaling_rules_threshold"},
		"deployment_revision_presets":   {"ck_deployment_revision_presets_strategy_settings_object", "ck_deployment_revision_presets_cluster_mode", "ck_deployment_revision_presets_cluster_size"},
		"model_cards":                   {"uq_model_cards_project_id_name", "ck_model_cards_access_level"},
		"metric_presets":                {"ck_metric_presets_rank"},
	} {
		for _, name := range names {
			expectRows(t, db, fmt.Sprintf(`SELECT count(*)::text FROM pg_constraint WHERE conrelid = 'public.%s'::regclass AND conname = '%s'`, table, name), [][]string{{"1"}})
		}
	}
	for _, name := range []string{"ix_deployments_strategy_settings", "ix_deployments_not_terminated", "ix_replicas_not_terminated", "ix_replica_groups_not_terminated",
		"ix_deployment_revision_presets_strategy_settings", "ix_metric_presets_created_at", "ix_model_cards_name"} {
		expectRows(t, db, fmt.Sprintf(`SELECT count(*)::text FROM pg_indexes WHERE schemaname = 'public' AND indexname = '%s'`, name), [][]string{{"1"}})
	}
}

// The failure message has the number of the rows and at most 20 of them with their names.
func TestFailureListsTheRowsWithTheirNames(t *testing.T) {
	t.Parallel()
	_, err := migratedDeployments(t, `INSERT INTO public.metric_presets (name, metric_name, query_template, rank, options)
		SELECT 'bad-' || n, 'm', 'x', -1, '{"filter_labels": [], "group_labels": []}' FROM generate_series(1, 25) AS n`)
	if err == nil {
		t.Fatal("the migration succeeded")
	}
	for _, want := range []string{"metric presets with a negative rank: 25 rows (at most 20 listed)", "(bad-"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not contain %q", err, want)
		}
	}
	if n := strings.Count(err.Error(), "(bad-"); n != 20 {
		t.Fatalf("listed %d rows, want 20", n)
	}
}

// A node of an old entity type is replaced by a node of the new type: the edges, shares, roles, labels
// and fields move with it.
func TestMetricPresetNodesMoveWithWhatRefersToThem(t *testing.T) {
	t.Parallel()
	db, err := migratedDeploymentsFrom(t, `
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('prometheus_query_preset', '{mp-agent}'), ('prometheus_query_preset_category', '{cat}');
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped) SELECT id, id, false FROM public.virtual_entities WHERE entity_id = '{mp-agent}';
INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) SELECT id, id, NULL FROM public.virtual_entities WHERE entity_id = '{mp-agent}';
INSERT INTO public.entity_shares (target_entity_type, target_entity_id, recipient_email) VALUES ('prometheus_query_preset', '{mp-agent}', 'a@example.com');
INSERT INTO public.roles (name, scope_type, scope_id) VALUES ('r', 'prometheus_query_preset', '{mp-agent}');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('prometheus_query_preset', '{mp-agent}', 'k', 'v');
INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('prometheus_query_preset', '{mp-agent}', 'f', 'x');
`, "unfinished_sessions")
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT entity_type FROM public.virtual_entities WHERE entity_id IN ('{mp-agent}', '{cat}') ORDER BY entity_type`, [][]string{{"metric_preset"}, {"metric_preset_category"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.virtual_entities WHERE entity_type LIKE 'prometheus%'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.entity_memberships m JOIN public.virtual_entities v ON v.id = m.virtual_entity_id AND v.id = m.member_entity_id WHERE v.entity_id = '{mp-agent}'`, [][]string{{"1"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.scope_bindings b JOIN public.virtual_entities v ON v.id = b.virtual_entity_id AND v.id = b.scope_entity_id WHERE v.entity_id = '{mp-agent}'`, [][]string{{"1"}})
	expectRows(t, db, `SELECT target_entity_type FROM public.entity_shares`, [][]string{{"metric_preset"}})
	expectRows(t, db, `SELECT scope_type FROM public.roles WHERE name = 'r'`, [][]string{{"metric_preset"}})
	expectRows(t, db, `SELECT entity_type FROM public.entity_labels`, [][]string{{"metric_preset"}})
	expectRows(t, db, `SELECT entity_type FROM public.entity_fields`, [][]string{{"metric_preset"}})
}

// The rows the migrations delete take their node, labels, shares and the roles scoped to them along.
func TestDeletedRowsTakeTheirNodesAlong(t *testing.T) {
	t.Parallel()
	db, err := migratedDeploymentsFrom(t, `
INSERT INTO public.deployment_revision_presets (id, runtime_variant, name, rank, image_id) VALUES ('{ghost}', '{missing}', 'orphan', 9, '{img}');
INSERT INTO public.runtime_variant_presets (id, runtime_variant, name, rank, preset_target, value_type, key) VALUES ('{card2}', '{missing}', 'orphan', 9, 'env', 'str', 'K');
INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('deployment_preset', '{ghost}'), ('runtime_variant_preset', '{card2}'), ('deployment', '{e8}'), ('deployment', '{e1}');
INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('deployment_preset', '{ghost}', 'k', 'v'), ('runtime_variant_preset', '{card2}', 'k', 'v'), ('deployment', '{e8}', 'k', 'v'), ('deployment', '{e1}', 'k', 'v');
INSERT INTO public.roles (name, scope_type, scope_id) VALUES ('r1', 'deployment_preset', '{ghost}'), ('r2', 'runtime_variant_preset', '{card2}'), ('r3', 'deployment', '{e8}'), ('r4', 'deployment', '{e1}');
INSERT INTO public.entity_shares (target_entity_type, target_entity_id, recipient_email) VALUES ('deployment_preset', '{ghost}', 'a@example.com'), ('runtime_variant_preset', '{card2}', 'a@example.com'), ('deployment', '{e8}', 'a@example.com'), ('deployment', '{e1}', 'a@example.com');
`, "roles_permissions")
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT entity_id::text FROM public.virtual_entities WHERE entity_type IN ('deployment_preset', 'runtime_variant_preset', 'deployment')`, [][]string{{deploymentIDs()["e1"]}})
	expectRows(t, db, `SELECT entity_id::text FROM public.entity_labels WHERE entity_type IN ('deployment_preset', 'runtime_variant_preset', 'deployment')`, [][]string{{deploymentIDs()["e1"]}})
	expectRows(t, db, `SELECT name FROM public.roles WHERE name IN ('r1', 'r2', 'r3', 'r4')`, [][]string{{"r4"}})
	expectRows(t, db, `SELECT target_entity_id::text FROM public.entity_shares`, [][]string{{deploymentIDs()["e1"]}})
}

// main does not clean up a deployment with a limit of 0 or less, a destroyed deployment can have -1 replicas and a
// cooldown of 0 means no wait.
func TestOutOfRangeValuesMoveToTheNearestMeaning(t *testing.T) {
	t.Parallel()
	db, err := migratedDeployments(t, `
UPDATE public.deployments SET revision_history_limit = 0 WHERE id = '{e1}';
UPDATE public.deployments SET replicas = -1, desired_replicas = -1 WHERE id = '{e4}';
UPDATE public.endpoint_auto_scaling_rules SET cooldown_seconds = 0 WHERE id = '{ru2}';
UPDATE public.deployment_revision_presets SET revision_history_limit = -1 WHERE id = '{drp}';
`)
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT revision_history_limit::text FROM public.deployments WHERE id = '{e1}'`, [][]string{{"2147483647"}})
	expectRows(t, db, `SELECT replica_count::text, desired_replica_count::text FROM public.deployments WHERE id = '{e4}'`, [][]string{{"0", "0"}})
	expectRows(t, db, `SELECT cooldown_seconds::text FROM public.deployment_auto_scaling_rules WHERE id = '{ru2}'`, [][]string{{"1"}})
	expectRows(t, db, `SELECT revision_history_limit::text FROM public.deployment_revision_presets WHERE id = '{drp}'`, [][]string{{"2147483647"}})
}

// A deployment that has ended keeps no replica group and no target revision.
func TestEndedDeploymentHasNoGroupAndNoTarget(t *testing.T) {
	t.Parallel()
	db, err := migratedDeployments(t, `UPDATE public.deployments SET primary_replica_group_id = '{g4}', deploying_revision_id = '{r2}' WHERE id = '{e4}'`)
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT primary_replica_group_id::text, target_replica_group_id::text, target_revision_id::text FROM public.deployments WHERE id = '{e4}'`, [][]string{{"NULL", "NULL", "NULL"}})
	expectRows(t, db, `SELECT count(*)::text FROM public.replica_groups WHERE id IN ('{g3}', '{g4}')`, [][]string{{"2"}})
}

// The preset of a rule on the agent is not changed; one without a type that a rule uses is a session preset.
func TestPresetOfAnAutoScalingRuleIsASessionPreset(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT target_type FROM public.metric_presets WHERE id = '{mp-prom}'`, [][]string{{"session"}})
}

func TestReplicasLoseTheirSessionColumn(t *testing.T) {
	t.Parallel()
	db := mustMigrateDeployments(t)
	expectRows(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'replicas' AND column_name = 'session'`, [][]string{{"0"}})
	expectRows(t, db, `SELECT conname FROM pg_constraint WHERE conrelid = 'public.sessions'::regclass AND confrelid = 'public.replicas'::regclass`,
		[][]string{{"fk_sessions_replica_id_replicas"}})
}

func TestIdleCheckerLabelsFollowTheMetricPresetLabels(t *testing.T) {
	t.Parallel()
	db, err := migratedDeploymentsFrom(t, `
INSERT INTO public.idle_checkers (id, name, target_session_types, spec) VALUES
	('0192b000-0000-7000-8000-0000000000c1', 'a', '{interactive}', '{"type": "utilization", "utilization": {"threshold": {"preset_id": "{mp-rec}", "threshold": "0.5",
		"filter_labels": [{"key": "session_id", "value": "x"}, {"key": "agent_id", "value": "agent-1"}, {"key": "agent_id", "value": "nope"}],
		"group_labels": ["session_id"]}}}');
`, "unfinished_sessions")
	if err != nil {
		t.Fatal(err)
	}
	expectRows(t, db, `SELECT settings -> 'filter_labels', settings -> 'group_labels' FROM public.idle_checkers WHERE name = 'a'`, [][]string{{
		`[{"key": "backendai_session_id", "value": "x"}, {"key": "backendai_agent_id", "value": "` + deploymentIDs()["agent"] + `"}, {"key": "backendai_agent_id", "value": "nope"}]`,
		`["backendai_session_id"]`}})
	expectRows(t, db, `SELECT target_type FROM public.metric_presets WHERE id = '{mp-rec}'`, [][]string{{"session"}})
}
