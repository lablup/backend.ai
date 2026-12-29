package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The rows of the bulk size, over the rows of the areas, to time the migrations. The columns are
// the ones the areas of the same tables set. They refer to the domain, the resource group, the
// agent, the storage volume and the default resource policies of the areas. Each user has a
// personal project and one keypair; the sessions, vfolders and audit logs are spread over them.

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
(uuid, username, email, password, status, role, domain_name, domain_id, resource_policy, sudo_session_enabled)
SELECT ` + user + `, 'bulk-' || n, 'bulk-' || n || '@example.com', $2, 'active', 'user', $3, $4::uuid, 'default', false` + series},
		{table: "keypairs", args: []any{s.users}, query: `INSERT INTO public.keypairs
(access_key, secret_key, "user", is_active, is_default, resource_policy)
SELECT 'AKIABULK' || lpad(n::text, 12, '0'), 'made-up-secret', ` + user + `, true, true, 'default'` + series},
		{table: "groups", args: []any{s.users, seedDomain}, query: `INSERT INTO public.groups
(id, name, type, creator_id, is_active, domain_name, total_resource_slots, allowed_vfolder_hosts, dotfiles, resource_policy)
SELECT ` + project + `, 'bulk-' || n, 'personal', ` + user + `, true, $2, '{}', '{}', '\x90', 'default'` + series},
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
    creator_id, cloneable, status, updated_at)
SELECT ` + folder + `, 'local:vf-vol1', $3, 'user:' || ` + user + `, 'bulk-' || n, 'general', 'rw', 'user', ` + user + `, ` + project + `,
    ` + user + `, false, 'ready', now() - interval '1 day'` + series},
		{table: "bulk_edges", args: []any{s.vfolders, max(s.users, 1)}, query: `INSERT INTO pg_temp.bulk_edges
SELECT 'vfolder', ` + folder + `, v.scope_type, v.scope_id` + series + `
CROSS JOIN LATERAL (VALUES ('vfolder', ` + folder + `), ('project', ` + project + `), ('user', ` + user + `)) AS v(scope_type, scope_id)`},
	}
}

// bulkSessionStatements adds ended sessions, their kernels and allocations. The kernels are dealt
// to the sessions in turn: the first one of a session is its main kernel.
func bulkSessionStatements(s bulkSize) []bulkStatement {
	owner := "((n - 1) % $2::int + 1)"
	user, project, session := bulkID(bulkUserKind, owner), bulkID(bulkProjectKind, owner), bulkID(bulkSessionKind, "n")
	series := " FROM generate_series(1, $1::int) AS n"
	// The number of kernels of session n.
	kernels := "($3::int / $1::int + CASE WHEN (n - 1) < $3::int % $1::int THEN 1 ELSE 0 END)"
	users, sessions, folders := max(s.users, 1), max(s.sessions, 1), s.vfolders
	// The session of kernel n, its place in it and the folder it mounts.
	ofKernel := "((n - 1) % $2::int + 1)"
	place := "((n - 1) / $2::int)"
	kernelOwner := "((" + ofKernel + " - 1) % $3::int + 1)"
	mounted := "((" + kernelOwner + " - 1) % greatest($4::int, 1) + 1)"
	mount := `CASE WHEN ` + mounted + ` <= $4::int AND (` + mounted + ` - 1) % $3::int + 1 = ` + kernelOwner + ` THEN
    jsonb_build_array(jsonb_build_object('name', 'bulk', 'vfsubpath', '.', 'host_path', '/mnt/vfroot/bulk',
        'vfid', 'user:' || ` + bulkID(bulkUserKind, kernelOwner) + ` || '/' || replace(` + bulkID(bulkVFolderKind, mounted) + `::text, '-', ''),
        'kernel_path', '/home/work/bulk', 'mount_perm', 'rw', 'usage_mode', 'general'))
ELSE '[]'::jsonb END`
	kernel := bulkID(bulkKernelKind, "n")
	return []bulkStatement{
		{table: "sessions", args: []any{s.sessions, users, s.kernels, groupTestID(1), seedDomain, seedDomainID}, query: `INSERT INTO public.sessions
(id, name, session_type, priority, job_priority, cluster_mode, cluster_size, options, resource_group_id, scaling_group_name,
    domain_name, domain_id, group_id, user_uuid, access_key, use_host_network, status, result, status_history,
    created_at, terminated_at, starts_at)
SELECT ` + session + `, 'bulk-' || n, 'INTERACTIVE', 10, 3,
    CASE WHEN ` + kernels + ` > 1 THEN 'MULTI_NODE' ELSE 'SINGLE_NODE' END, greatest(` + kernels + `, 1), '{}', $4::uuid, 's-fifo',
    $5, $6::uuid, ` + project + `, ` + user + `, 'AKIABULK' || lpad(` + owner + `::text, 12, '0'), false, 'TERMINATED', 'SUCCESS',
    jsonb_build_object('PENDING', t.created, 'TERMINATED', t.ended), t.created, t.ended, t.created` + series + `
CROSS JOIN LATERAL (SELECT now() - make_interval(mins => n % 129600 + 120) AS created,
    now() - make_interval(mins => n % 129600 + 60) AS ended) AS t`},
		{table: "bulk_edges", args: []any{s.sessions, users}, query: `INSERT INTO pg_temp.bulk_edges
SELECT 'session', ` + session + `, v.scope_type, v.scope_id` + series + `
CROSS JOIN LATERAL (VALUES ('session', ` + session + `), ('project', ` + project + `), ('user', ` + user + `)) AS v(scope_type, scope_id)`},
		{table: "kernels", args: []any{s.kernels, sessions, users, folders, groupTestID(1), seedDomain}, query: `INSERT INTO public.kernels
(id, session_id, session_type, cluster_mode, cluster_size, cluster_role, cluster_idx, local_rank, cluster_hostname,
    scaling_group, resource_group_id, agent, domain_name, group_id, user_uuid, access_key, image, architecture,
    occupied_shares, environ, vfolder_mounts, resource_opts, repl_in_port, repl_out_port, stdin_port, stdout_port,
    use_host_network, status, result, status_changed, created_at, terminated_at, starts_at)
SELECT ` + kernel + `, s.id, s.session_type, s.cluster_mode, s.cluster_size,
    CASE WHEN ` + place + ` = 0 THEN 'main' ELSE 'sub' END, greatest(` + place + `, 1), ` + place + `,
    CASE WHEN ` + place + ` = 0 THEN 'main1' ELSE 'sub' || ` + place + ` END,
    's-fifo', $5::uuid, 's-agent-alive', $6, s.group_id, s.user_uuid, s.access_key, 'cr.example.com/s/python:3.13', 'x86_64',
    '{}', ARRAY['LANG=en_US.UTF-8', 'BULK=1'], ` + mount + `, '{"shmem": "67108864"}', 2000, 2001, 2002, 2003,
    false, 'TERMINATED', 'SUCCESS', s.terminated_at, s.created_at, s.terminated_at, s.starts_at` + series + `
JOIN public.sessions s ON s.id = ` + bulkID(bulkSessionKind, ofKernel)},
		{table: "resource_allocations", args: []any{s.kernels}, query: `INSERT INTO public.resource_allocations
(kernel_id, slot_name, requested, used, used_at, free_at)
SELECT ` + kernel + `, v.slot_name, v.quantity, v.quantity, now() - interval '1 day', now()` + series + `
CROSS JOIN (VALUES ('cpu', 2), ('mem', 1073741824)) AS v(slot_name, quantity)`},
	}
}

// bulkLogStatements adds the session histories and the audit logs.
func bulkLogStatements(s bulkSize) []bulkStatement {
	series := " FROM generate_series(1, $1::int) AS n"
	ofSession := bulkID(bulkSessionKind, "((n - 1) % $2::int + 1)")
	return []bulkStatement{
		{table: "session_scheduling_history", args: []any{s.histories, max(s.sessions, 1)}, query: `INSERT INTO public.session_scheduling_history
(id, session_id, phase, from_status, to_status, result, message, attempts, created_at, updated_at)
SELECT ` + bulkID(bulkHistoryKind, "n") + `, ` + ofSession + `, 'terminate-sessions', 'TERMINATING', 'TERMINATED', 'SUCCESS',
    'made-up message ' || n, 1, t.at, t.at` + series + `
CROSS JOIN LATERAL (SELECT now() - make_interval(mins => n % 129600) AS at) AS t`},
		{table: "audit_logs", args: []any{s.auditLogs, max(s.sessions, 1), max(s.users, 1)}, query: `INSERT INTO public.audit_logs
(id, entity_type, operation, entity_id, created_at, action_id, request_id, triggered_by, description, duration, status, action_name)
SELECT ` + bulkID(bulkAuditKind, "n") + `, 'session', 'create', ` + ofSession + `, now() - make_interval(mins => n % 259200),
    public.uuid_generate_v7(), 'req-' || n, ` + bulkID(bulkUserKind, "((n - 1) % $3::int + 1)") + `::text, 'made-up action',
    interval '10 milliseconds', 'success', 'session.create'` + series},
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
