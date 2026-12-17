-- name: CreateRolePreset :one
INSERT INTO role_presets (name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner)
VALUES (@name, sqlc.narg(role_name_template), @scope_type, sqlc.narg(scope_id), @auto_assign, @auto_assign_to_owner)
RETURNING id, name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner, state, created_at, updated_at;

-- name: GetRolePreset :one
SELECT id, name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner, state, created_at, updated_at
FROM role_presets
WHERE id = @id;

-- name: LockRolePreset :one
SELECT id, name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner, state, created_at, updated_at
FROM role_presets
WHERE id = @id
FOR UPDATE;

-- name: LockRolePresetByName :one
-- The preset of a name, a scope type and a scope id (NULL for every scope of the type), of any state.
SELECT id, name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner, state, created_at, updated_at
FROM role_presets
WHERE name = @name AND scope_type = @scope_type
    AND (scope_id = sqlc.narg(scope_id) OR (scope_id IS NULL AND sqlc.narg(scope_id) IS NULL))
FOR UPDATE;

-- name: UpdateRolePreset :one
UPDATE role_presets
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    role_name_template = CASE
        WHEN @clear_template::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(role_name_template)::text, role_name_template)
    END,
    auto_assign = COALESCE(sqlc.narg(auto_assign)::boolean, auto_assign),
    auto_assign_to_owner = COALESCE(sqlc.narg(auto_assign_to_owner)::boolean, auto_assign_to_owner),
    updated_at = now()
WHERE id = @id
RETURNING id, name, role_name_template, scope_type, scope_id, auto_assign, auto_assign_to_owner, state, created_at, updated_at;

-- name: TouchRolePreset :one
UPDATE role_presets SET updated_at = now() WHERE id = @id RETURNING updated_at;

-- name: SoftDeleteRolePreset :one
UPDATE role_presets
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id;

-- name: RestoreRolePreset :one
UPDATE role_presets
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted'
RETURNING id;

-- name: DeleteRolePreset :execrows
DELETE FROM role_presets
WHERE id = @id AND state = 'deleted';

-- name: ListRolePresetPermissions :many
SELECT id, role_preset_id, entity_type, permission, created_at
FROM role_permission_presets
WHERE role_preset_id = ANY(@preset_ids::uuid[])
ORDER BY role_preset_id, entity_type, permission;

-- name: GetRolePresetPermission :one
SELECT id, role_preset_id, entity_type, permission, created_at
FROM role_permission_presets
WHERE id = @id;

-- name: ListRolePresetPermissionOwners :many
SELECT id, role_preset_id
FROM role_permission_presets
WHERE id = ANY(@ids::uuid[]);

-- name: InsertRolePresetPermission :one
INSERT INTO role_permission_presets (role_preset_id, entity_type, permission)
VALUES (@role_preset_id, @entity_type, @permission)
ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
RETURNING id, role_preset_id, entity_type, permission, created_at;

-- name: DeleteRolePresetPermission :execrows
DELETE FROM role_permission_presets WHERE id = @id;

-- name: ListDerivedRoles :many
-- A batch of the roles made from a preset after a role id, with the name of their scope.
SELECT r.id, r.scope_type, r.scope_id,
    COALESCE(d.name, p.name, u.username, g.name, '')::text AS scope_name
FROM roles r
LEFT JOIN domains d ON r.scope_type = 'domain' AND d.id = r.scope_id
LEFT JOIN projects p ON r.scope_type = 'project' AND p.id = r.scope_id
LEFT JOIN users u ON r.scope_type = 'user' AND u.id = r.scope_id
LEFT JOIN global_entities g ON r.scope_type = 'global' AND g.id = r.scope_id
WHERE r.role_preset_id = @role_preset_id AND r.id > @after
ORDER BY r.id
LIMIT @batch;

-- name: RenameRoles :exec
UPDATE roles r
SET name = n.name, updated_at = now()
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@names::text[]) AS name) AS n
WHERE r.id = n.id;

-- name: SetRolesAutoAssign :exec
UPDATE roles SET auto_assign = @auto_assign, updated_at = now() WHERE id = ANY(@ids::uuid[]);

-- name: DeletePermissionsOutsidePreset :exec
DELETE FROM permissions x
WHERE x.role_id = ANY(@role_ids::uuid[])
    AND NOT EXISTS (
        SELECT 1 FROM role_permission_presets p
        WHERE p.role_preset_id = @role_preset_id AND p.entity_type = x.entity_type AND p.permission = x.permission);

-- name: InsertPresetPermissions :exec
INSERT INTO permissions (role_id, entity_type, permission)
SELECT r, p.entity_type, p.permission
FROM unnest(@role_ids::uuid[]) AS r
CROSS JOIN role_permission_presets p
WHERE p.role_preset_id = @role_preset_id
ORDER BY r, p.entity_type, p.permission
ON CONFLICT (role_id, entity_type, permission) DO NOTHING;

-- name: TouchRoles :exec
UPDATE roles SET updated_at = now() WHERE id = ANY(@ids::uuid[]);
