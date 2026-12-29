package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The rows of the bulk size, over the rows of the areas, to time the migrations. They set the
// columns v1 fills when it creates and runs what they are (bulk_values.go). A column v1 fills only
// when a request or a user sets it, such as a startup command or a tag, stays empty. So does
// kernel_group_id: the kernels have no kernel group, as the ones of earlier releases, so 0018 makes
// the groups. They refer to the domain, the resource group, the agent, the image, the storage
// volume and the default resource policies of the areas. Each user has a personal project and one
// keypair; the sessions, vfolders and audit logs are spread over them.

// The default bulk size is an estimate of a large installation: no database was counted for it.
const (
	defaultBulkUsers     = 1_000
	defaultBulkSessions  = 100_000
	defaultBulkKernels   = 100_000
	defaultBulkHistories = 300_000
	defaultBulkAuditLogs = 1_000_000
	defaultBulkVFolders  = 10_000
)

// bulkSize is the number of rows of the bulk size of each table. A kernel row comes with two
// resource allocations, and a user, a session and a vfolder with their nodes of the graph.
type bulkSize struct {
	users, sessions, kernels, histories, auditLogs, vfolders int
}

func defaultBulk() bulkSize {
	return bulkSize{
		users: defaultBulkUsers, sessions: defaultBulkSessions, kernels: defaultBulkKernels,
		histories: defaultBulkHistories, auditLogs: defaultBulkAuditLogs, vfolders: defaultBulkVFolders,
	}
}

// check rejects a size whose rows would refer to rows that are not there.
func (s bulkSize) check() error {
	if min(s.users, s.sessions, s.kernels, s.histories, s.auditLogs, s.vfolders) < 0 {
		return fmt.Errorf("a number of bulk rows is negative")
	}
	if s.users == 0 && s.sessions+s.vfolders > 0 {
		return fmt.Errorf("bulk sessions and vfolders need bulk users")
	}
	if s.sessions == 0 && s.kernels+s.histories > 0 {
		return fmt.Errorf("bulk kernels and session histories need bulk sessions")
	}
	return nil
}

// bulkID is the SQL of the id of the n-th bulk row of a kind, where n is an SQL expression.
func bulkID(kind int, n string) string {
	return fmt.Sprintf("('33520000-0000-7000-8%03x-' || lpad(to_hex(%s), 12, '0'))::uuid", kind, n)
}

// The kinds of bulkID.
const (
	bulkUserKind = iota + 1
	bulkProjectKind
	bulkSessionKind
	bulkKernelKind
	bulkHistoryKind
	bulkVFolderKind
	bulkAuditKind
)

// bulkStatement is one INSERT ... SELECT of generate_series and its arguments.
type bulkStatement struct {
	table string
	query string
	args  []any
}

// insertBulk adds the rows of s in tx.
func insertBulk(ctx context.Context, tx pgx.Tx, s bulkSize) error {
	for _, st := range bulkStatements(s) {
		if _, err := tx.Exec(ctx, st.query, st.args...); err != nil {
			return fmt.Errorf("add the bulk rows of %s: %w", st.table, err)
		}
	}
	return nil
}

func bulkStatements(s bulkSize) []bulkStatement {
	list := []bulkStatement{{table: "bulk_edges", query: `CREATE TEMPORARY TABLE pg_temp.bulk_edges
(entity_type text, entity_id uuid, scope_type text, scope_id uuid) ON COMMIT DROP`}}
	list = append(list, bulkUserStatements(s)...)
	list = append(list, bulkVFolderStatements(s)...)
	list = append(list, bulkSessionStatements(s)...)
	list = append(list, bulkLogStatements(s)...)
	return append(list, bulkGraphStatements()...)
}

func bulkUserStatements(s bulkSize) []bulkStatement {
	user, project := bulkID(bulkUserKind, "n"), bulkID(bulkProjectKind, "n")
	series := " FROM generate_series(1, $1::int) AS n"
	return []bulkStatement{
		{table: "users", args: []any{s.users, bcryptHash, seedDomain, seedDomainID}, query: `INSERT INTO public.users
(uuid, username, email, password, need_password_change, full_name, description, status, status_info, role, domain_name,
    domain_id, resource_policy, sudo_session_enabled)
SELECT ` + user + `, 'bulk-' || n, 'bulk-' || n || '@example.com', $2, false, 'Bulk User ' || n, 'made-up user ' || n,
    'active', 'admin-requested', 'user', $3, $4::uuid, 'default', false` + series},
		{table: "keypairs", args: []any{s.users}, query: `INSERT INTO public.keypairs
(access_key, secret_key, "user", is_active, is_default, resource_policy, ssh_public_key, ssh_private_key)
SELECT 'AKIABULK' || lpad(n::text, 12, '0'), 'made-up-' || md5(n::text), ` + user + `, true, true, 'default',
    'ssh-rsa ' || ` + randomText("n", 12) + `, 'made-up-private-key-' || ` + randomText("n", 50) + series},
		{table: "groups", args: []any{s.users, seedDomain}, query: `INSERT INTO public.groups
(id, name, description, type, creator_id, is_active, domain_name, total_resource_slots, allowed_vfolder_hosts, dotfiles,
    resource_policy)
SELECT ` + project + `, 'bulk-' || n, 'made-up personal project', 'personal', ` + user + `, true, $2, '{}', '{}', '\x90', 'default'` + series},
		{table: "association_groups_users", args: []any{s.users}, query: `INSERT INTO public.association_groups_users (user_id, group_id)
SELECT ` + user + `, ` + project + series},
		{table: "bulk_edges", args: []any{s.users, seedDomainID, globalID}, query: `INSERT INTO pg_temp.bulk_edges
SELECT e.entity_type, e.entity_id, v.scope_type, v.scope_id
FROM (SELECT 'user' AS entity_type, ` + user + ` AS entity_id` + series + `
    UNION ALL SELECT 'project', ` + project + series + `) AS e
CROSS JOIN LATERAL (VALUES (e.entity_type, e.entity_id), ('domain', $2::uuid), ('global', $3::uuid)) AS v(scope_type, scope_id)`},
	}
}

func bulkVFolderStatements(s bulkSize) []bulkStatement {
	owner := "((n - 1) % $2::int + 1)"
	user, project, folder := bulkID(bulkUserKind, owner), bulkID(bulkProjectKind, owner), bulkID(bulkVFolderKind, "n")
	series := " FROM generate_series(1, $1::int) AS n"
	return []bulkStatement{
		{table: "vfolders", args: []any{s.vfolders, max(s.users, 1), seedDomain}, query: `INSERT INTO public.vfolders
(id, host, domain_name, quota_scope_id, name, usage_mode, default_mount_permission, ownership_type, "user", "group",
    creator, creator_id, cloneable, status, status_history, status_changed, updated_at)
SELECT ` + folder + `, 'local:vf-vol1', $3, 'user:' || ` + user + `, 'bulk-' || n, 'general', 'rw', 'user', ` + user + `, ` + project + `,
    'bulk-' || ` + owner + ` || '@example.com', ` + user + `, false, 'ready',
    jsonb_build_object('ready', now() - interval '1 day'), now() - interval '1 day', now() - interval '1 day'` + series},
		{table: "bulk_edges", args: []any{s.vfolders, max(s.users, 1)}, query: `INSERT INTO pg_temp.bulk_edges
SELECT 'vfolder', ` + folder + `, v.scope_type, v.scope_id` + series + `
CROSS JOIN LATERAL (VALUES ('vfolder', ` + folder + `), ('project', ` + project + `), ('user', ` + user + `)) AS v(scope_type, scope_id)`},
	}
}

// bulkSessionStatements adds ended sessions, their kernels and allocations. The kernels are dealt
// to the sessions in turn: the first one of a session is its main kernel. A session and its kernels
// mount one folder of their user, when the folders reach that user.
func bulkSessionStatements(s bulkSize) []bulkStatement {
	users, sessions, folders := max(s.users, 1), max(s.sessions, 1), s.vfolders
	owner := "((n - 1) % $2::int + 1)"
	user, project, session := bulkID(bulkUserKind, owner), bulkID(bulkProjectKind, owner), bulkID(bulkSessionKind, "n")
	series := " FROM generate_series(1, $1::int) AS n"
	// The number of kernels of session n.
	kernels := "($3::int / greatest($1::int, 1) + CASE WHEN (n - 1) < $3::int % greatest($1::int, 1) THEN 1 ELSE 0 END)"
	// The session of kernel n, its place in it and its user.
	ofKernel := "((n - 1) % $2::int + 1)"
	place := "((n - 1) / $2::int)"
	kernelOwner := "((" + ofKernel + " - 1) % $3::int + 1)"
	kernel := bulkID(bulkKernelKind, "n")
	mounts, groupMounts := bulkMounts(owner, "$7::int")
	kernelMounts, _ := bulkMounts(kernelOwner, "$4::int")
	return []bulkStatement{
		{table: "sessions", args: []any{s.sessions, users, s.kernels, groupTestID(1), seedDomain, seedDomainID, folders, imageID(1)}, query: `INSERT INTO public.sessions
(id, creation_id, name, session_type, priority, job_priority, cluster_mode, cluster_size, options, resource_group_id,
    scaling_group_name, domain_name, domain_id, group_id, user_uuid, access_key, agent_ids, images, image_ids, environ,
    vfolder_mounts, use_host_network, network_type, status, status_info, status_data, result, status_history,
    created_at, terminated_at, starts_at)
SELECT ` + session + `, md5('creation-' || n), 'bulk-' || n, 'INTERACTIVE', 10, 3,
    CASE WHEN ` + kernels + ` > 1 THEN 'MULTI_NODE' ELSE 'SINGLE_NODE' END, greatest(` + kernels + `, 1),
    jsonb_build_object('kernel_groups', CASE WHEN ` + kernels + ` > 1 THEN
            jsonb_build_array(` + bulkKernelGroup("'main'", "1", "img.id", groupMounts) + `, ` +
			bulkKernelGroup("'sub'", kernels+" - 1", "img.id", groupMounts) + `)
        ELSE jsonb_build_array(` + bulkKernelGroup("'main'", "1", "img.id", groupMounts) + `) END,
        'handler_options', '{"default": {"timeout": null, "max_retry_count": 5}, "by_handler": {}}'::jsonb,
        'agent_selection_policy', 'preferred', 'interpolation', ` + bulkInterpolation + `),
    $4::uuid, 's-fifo', $5, $6::uuid, ` + project + `, ` + user + `, 'AKIABULK' || lpad(` + owner + `::text, 12, '0'),
    ARRAY['s-agent-alive'], ARRAY[img.name], ARRAY[img.id], ` + bulkEnviron + `, ` + mounts + `, false, 'volatile',
    'TERMINATED', 'user-requested', '{"kernel": {"exit_code": 0}}'::jsonb, 'SUCCESS',
    ` + bulkHistory("t.created", "t.ended") + `, t.created, t.ended, t.created + interval '30 seconds'` + series + `
CROSS JOIN LATERAL (SELECT now() - make_interval(mins => n % 129600 + 120) AS created,
    now() - make_interval(mins => n % 129600 + 60) AS ended) AS t
JOIN public.images img ON img.id = $8::uuid`},
		{table: "bulk_edges", args: []any{s.sessions, users}, query: `INSERT INTO pg_temp.bulk_edges
SELECT 'session', ` + session + `, v.scope_type, v.scope_id` + series + `
CROSS JOIN LATERAL (VALUES ('session', ` + session + `), ('project', ` + project + `), ('user', ` + user + `)) AS v(scope_type, scope_id)`},
		{table: "kernels", args: []any{s.kernels, sessions, users, folders, groupTestID(1), seedDomain, imageID(1)}, query: `INSERT INTO public.kernels
(id, session_id, session_creation_id, session_name, session_type, cluster_mode, cluster_size, cluster_role, cluster_idx,
    local_rank, cluster_hostname, scaling_group, resource_group_id, agent, agent_addr, domain_name, group_id, user_uuid,
    access_key, image, image_id, architecture, registry, container_id, occupied_shares, environ, mounts, vfolder_mounts,
    attached_devices, resource_opts, internal_data, preopen_ports, repl_in_port, repl_out_port, stdin_port, stdout_port,
    service_ports, kernel_host, gids, use_host_network, status, status_info, status_data, status_history, result, status_changed,
    created_at, terminated_at, starts_at, last_stat, last_observed_at, container_log)
SELECT ` + kernel + `, s.id, s.creation_id, s.name, s.session_type, s.cluster_mode, s.cluster_size,
    CASE WHEN ` + place + ` = 0 THEN 'main' ELSE 'sub' END, greatest(` + place + `, 1), ` + place + `,
    CASE WHEN ` + place + ` = 0 THEN 'main1' ELSE 'sub' || ` + place + ` END,
    's-fifo', $5::uuid, 's-agent-alive', 'tcp://192.0.2.1:6001', $6, s.group_id, s.user_uuid, s.access_key,
    img.name, img.id, img.architecture, img.registry, md5('container-' || n) || md5('container+' || n), '{}',
    ARRAY['LANG=en_US.UTF-8', 'BACKEND_MODEL_NAME=made-up', 'BULK=1', 'TZ=Asia/Seoul'],
    CASE WHEN ` + kernelMounts + ` = '[]'::jsonb THEN '{}'::varchar[] ELSE ARRAY['bulk']::varchar[] END, ` + kernelMounts + `,
    ` + bulkDevices + `, '{"shmem": "67108864"}', ` + bulkInternalData(kernelOwner) + `, '{}'::int[], 2000, 2001, 2002, 2003,
    ` + bulkServicePorts + `, '192.0.2.1', '{}'::int[], false, 'TERMINATED', 'user-requested', '{"kernel": {"exit_code": 0}}',
    ` + bulkHistory("s.created_at", "s.terminated_at") + `, 'SUCCESS', s.terminated_at, s.created_at, s.terminated_at,
    s.starts_at, ` + bulkStat + `, s.terminated_at, ` + bulkLog("n") + series + `
JOIN public.sessions s ON s.id = ` + bulkID(bulkSessionKind, ofKernel) + `
JOIN public.images img ON img.id = $7::uuid`},
		{table: "resource_allocations", args: []any{s.kernels}, query: `INSERT INTO public.resource_allocations
(kernel_id, slot_name, requested, used, used_at, free_at, reserved_at, prereserved_at)
SELECT ` + kernel + `, v.slot_name, v.quantity, v.quantity, now() - interval '1 day', now(),
    now() - interval '1 day', now() - interval '1 day'` + series + `
CROSS JOIN (VALUES ('cpu', 2), ('mem', 1073741824)) AS v(slot_name, quantity)`},
	}
}

// bulkMounts is the SQL of the mounts of the user of number owner, an SQL expression, when the
// folders, their number, reach that user: vfolder_mounts of a session and a kernel, and the mounts
// of a kernel group of the options.
func bulkMounts(owner, folders string) (string, string) {
	// Folder n belongs to the user of number (n - 1) % users + 1, so a user up to the number of
	// folders has the folder of its own number.
	when := "CASE WHEN " + owner + " <= " + folders + " THEN "
	id := bulkID(bulkVFolderKind, owner)
	mounts := when + `jsonb_build_array(jsonb_build_object('name', 'bulk', 'vfsubpath', '.', 'host_path', '/mnt/vfroot/bulk',
        'vfid', 'user:' || ` + bulkID(bulkUserKind, owner) + ` || '/' || replace(` + id + `::text, '-', ''),
        'kernel_path', '/home/work/bulk', 'mount_perm', 'rw', 'usage_mode', 'general'))
    ELSE '[]'::jsonb END`
	group := when + `jsonb_build_array(jsonb_build_object('vfolder_id', ` + id + `,
        'mount_destination', '/home/work/bulk', 'mount_perm', 'rw', 'subpath', '.'))
    ELSE '[]'::jsonb END`
	return mounts, group
}

// bulkLogStatements adds the session histories and the audit logs.
func bulkLogStatements(s bulkSize) []bulkStatement {
	series := " FROM generate_series(1, $1::int) AS n"
	ofSession := bulkID(bulkSessionKind, "((n - 1) % $2::int + 1)")
	return []bulkStatement{
		{table: "session_scheduling_history", args: []any{s.histories, max(s.sessions, 1)}, query: `INSERT INTO public.session_scheduling_history
(id, session_id, phase, from_status, to_status, result, message, sub_steps, attempts, created_at, updated_at)
SELECT ` + bulkID(bulkHistoryKind, "n") + `, ` + ofSession + `, 'terminate-sessions', 'TERMINATING', 'TERMINATED', 'SUCCESS',
    'terminate-sessions success', jsonb_build_array(jsonb_build_object('step', 'terminate_kernel', 'result', 'SUCCESS',
        'error_code', null, 'message', null, 'started_at', t.at, 'ended_at', t.at)), 1, t.at, t.at` + series + `
CROSS JOIN LATERAL (SELECT now() - make_interval(mins => n % 129600) AS at) AS t`},
		// A log of a size with no session or user names none, as the records of v1 about no entity
		// (models/audit_log/creators.py, DanglingAuditLogCreator).
		{table: "audit_logs", args: []any{s.auditLogs, s.sessions, s.users}, query: `INSERT INTO public.audit_logs
(id, entity_type, operation, entity_id, created_at, action_id, request_id, triggered_by, description, duration, status,
    action_name, action_kind, client_ip)
SELECT ` + bulkID(bulkAuditKind, "n") + `, 'session', 'create',
    CASE WHEN $2::int > 0 THEN ` + bulkID(bulkSessionKind, "((n - 1) % greatest($2::int, 1) + 1)") + ` END,
    now() - make_interval(mins => n % 259200), public.uuid_generate_v7(), 'req-' || n,
    CASE WHEN $3::int > 0 THEN ` + bulkID(bulkUserKind, "((n - 1) % greatest($3::int, 1) + 1)") + `::text END, 'made-up action',
    interval '10 milliseconds', 'success', 'session.create',
    CASE WHEN $2::int > 0 THEN 'single_entity' ELSE 'global' END, '192.0.2.2'` + series},
	}
}

// bulkGraphStatements adds the nodes of bulk_edges and the own and govern edges from each scope,
// and the capped own edge of the user in its personal project.
func bulkGraphStatements() []bulkStatement {
	const edges = ` FROM pg_temp.bulk_edges e
JOIN public.virtual_entities m ON m.entity_type = e.entity_type AND m.entity_id = e.entity_id
JOIN public.virtual_entities o ON o.entity_type = e.scope_type AND o.entity_id = e.scope_id`
	return []bulkStatement{
		{table: "virtual_entities", query: `INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT DISTINCT entity_type, entity_id FROM pg_temp.bulk_edges`},
		{table: "entity_memberships", query: `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id)
SELECT o.id, m.id` + edges},
		{table: "scope_bindings", query: `INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id)
SELECT m.id, o.id` + edges},
		{table: "entity_memberships", query: `INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT o.id, m.id, true FROM public.groups g
JOIN public.virtual_entities o ON o.entity_type = 'project' AND o.entity_id = g.id
JOIN public.virtual_entities m ON m.entity_type = 'user' AND m.entity_id = g.creator_id
WHERE g.id::text LIKE '33520000-%'`},
		{table: "entity_membership_caps", query: `INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT e.id, 1, true FROM public.entity_memberships e
JOIN public.virtual_entities o ON o.id = e.virtual_entity_id
WHERE e.capped AND o.entity_id::text LIKE '33520000-%'`},
	}
}
