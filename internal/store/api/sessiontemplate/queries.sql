-- name: CreateSessionTemplate :one
INSERT INTO session_templates (name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state)
VALUES (@name, @domain_id, sqlc.narg(project_id), @user_id, @session_type, @cluster_mode, sqlc.narg(tag), sqlc.narg(resource_group_id), 'ready')
RETURNING id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at;

-- name: GetSessionTemplate :one
SELECT id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at
FROM session_templates
WHERE id = @id;

-- name: LockSessionTemplate :one
SELECT id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at
FROM session_templates
WHERE id = @id
FOR UPDATE;

-- name: UpdateSessionTemplate :one
UPDATE session_templates
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    session_type = COALESCE(sqlc.narg(session_type)::varchar, session_type),
    cluster_mode = COALESCE(sqlc.narg(cluster_mode)::varchar, cluster_mode),
    tag = CASE WHEN @clear_tag::boolean THEN NULL ELSE COALESCE(sqlc.narg(tag)::varchar, tag) END,
    resource_group_id = CASE WHEN @clear_resource_group::boolean THEN NULL ELSE COALESCE(sqlc.narg(resource_group_id)::uuid, resource_group_id) END,
    updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at;

-- name: SoftDeleteSessionTemplate :one
UPDATE session_templates
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at;

-- name: RestoreSessionTemplate :one
-- A template is restored while its user, and its project when it has one, are ready.
UPDATE session_templates
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE session_templates.id = @id AND state = 'deleted'
  AND EXISTS (SELECT 1 FROM users u WHERE u.id = session_templates.user_id AND u.state = 'ready')
  AND (session_templates.project_id IS NULL OR EXISTS (SELECT 1 FROM projects p WHERE p.id = session_templates.project_id AND p.state = 'ready'))
RETURNING id, name, domain_id, project_id, user_id, session_type, cluster_mode, tag, resource_group_id, state, deleted_at, created_at, updated_at;

-- name: DeleteSessionTemplate :execrows
DELETE FROM session_templates WHERE id = @id AND state = 'deleted';

-- name: GetTemplateOwner :one
SELECT u.domain_id, u.state
FROM users u
WHERE u.id = @id;

-- name: GetTemplateProject :one
SELECT p.domain_id, p.state
FROM projects p
WHERE p.id = @id;

-- name: InsertKernelGroup :one
INSERT INTO session_template_kernel_groups (session_template_id, role, replica_count, image_id, shmem, startup_command, bootstrap_script)
VALUES (@session_template_id, @role, @replica_count, sqlc.narg(image_id), sqlc.narg(shmem), sqlc.narg(startup_command), sqlc.narg(bootstrap_script))
RETURNING id;

-- name: InsertGroupEnviron :exec
INSERT INTO session_template_kernel_group_environ (kernel_group_id, key, value)
SELECT @kernel_group_id::uuid, e.key, e.value
FROM (SELECT unnest(@keys::text[]) AS key, unnest(@values::text[]) AS value) e;

-- name: InsertGroupSlots :execrows
INSERT INTO session_template_kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity)
SELECT @kernel_group_id::uuid, t.id, s.quantity
FROM (SELECT unnest(@slot_names::text[]) AS slot_name, unnest(@quantities::numeric[]) AS quantity) s
JOIN resource_slot_types t ON t.slot_name = s.slot_name;

-- name: InsertGroupMounts :exec
INSERT INTO session_template_kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
SELECT @kernel_group_id::uuid, m.vfolder_id, m.subpath, m.destination, NULLIF(m.perm, '')
FROM (SELECT unnest(@vfolder_ids::uuid[]) AS vfolder_id, unnest(@subpaths::text[]) AS subpath,
             unnest(@destinations::text[]) AS destination, unnest(@perms::text[]) AS perm) m;

-- name: InsertTemplateAgents :execrows
INSERT INTO session_template_agent_relations (session_template_id, agent_id)
SELECT @session_template_id::uuid, a.id FROM agents a WHERE a.id = ANY(@agent_ids::uuid[])
ON CONFLICT DO NOTHING;

-- name: DeleteTemplateKernelGroups :exec
DELETE FROM session_template_kernel_groups WHERE session_template_id = @session_template_id;

-- name: DeleteTemplateAgents :exec
DELETE FROM session_template_agent_relations WHERE session_template_id = @session_template_id;

-- name: ListKernelGroups :many
SELECT id, session_template_id, role, replica_count, image_id, shmem, startup_command, bootstrap_script
FROM session_template_kernel_groups
WHERE session_template_id = ANY(@ids::uuid[])
ORDER BY session_template_id, (role <> 'main'), role;

-- name: ListGroupEnviron :many
SELECT kernel_group_id, key, value
FROM session_template_kernel_group_environ
WHERE kernel_group_id = ANY(@ids::uuid[])
ORDER BY kernel_group_id, key;

-- name: ListGroupSlots :many
SELECT s.kernel_group_id, t.slot_name, s.quantity::text AS quantity
FROM session_template_kernel_group_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.kernel_group_id = ANY(@ids::uuid[])
ORDER BY s.kernel_group_id, t.slot_name;

-- name: ListGroupMounts :many
SELECT kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm
FROM session_template_kernel_group_vfolder_mounts
WHERE kernel_group_id = ANY(@ids::uuid[])
ORDER BY kernel_group_id, mount_destination;

-- name: ListTemplateAgents :many
SELECT session_template_id, agent_id
FROM session_template_agent_relations
WHERE session_template_id = ANY(@ids::uuid[])
ORDER BY session_template_id, agent_id;
