-- name: LockPermissionRole :one
-- The role that owns permissions, locked while its permission list changes.
SELECT id, state, source, scope_type, updated_at
FROM roles
WHERE id = @id
FOR UPDATE;

-- name: TouchRolePermissions :one
UPDATE roles SET updated_at = now() WHERE id = @id RETURNING updated_at;

-- name: ListRolePermissions :many
SELECT id, role_id, entity_type, permission, all_fields, created_at
FROM permissions
WHERE role_id = ANY(@role_ids::uuid[])
ORDER BY role_id, entity_type, permission;

-- name: GetPermission :one
SELECT id, role_id, entity_type, permission, all_fields, created_at
FROM permissions
WHERE id = @id;

-- name: ListPermissionFields :many
SELECT permission_id, path
FROM permission_fields
WHERE permission_id = ANY(@permission_ids::uuid[])
ORDER BY permission_id, path;

-- name: InsertRolePermission :one
INSERT INTO permissions (role_id, entity_type, permission, all_fields)
VALUES (@role_id, @entity_type, @permission, true)
ON CONFLICT (role_id, entity_type, permission) DO NOTHING
RETURNING id, role_id, entity_type, permission, all_fields, created_at;

-- name: DeleteRolePermission :execrows
DELETE FROM permissions WHERE id = @id;

-- name: PermissionOwnerRoles :many
SELECT id, role_id FROM permissions WHERE id = ANY(@ids::uuid[]);

-- name: SelectScopeAdminBits :many
-- The bits of `scope_admin` the user holds through the ready roles owned by each scope itself.
-- A role of an upper scope, a superadmin and a monitor do not count.
SELECT r.scope_type::text AS scope_type, r.scope_id::uuid AS scope_id, bit_or(p.permission)::smallint AS granted
FROM unnest(@scope_types::text[]) WITH ORDINALITY AS t(scope_type, ord)
JOIN unnest(@scope_ids::uuid[]) WITH ORDINALITY AS i(scope_id, ord) ON i.ord = t.ord
JOIN roles AS r ON r.scope_type = t.scope_type AND r.scope_id = i.scope_id AND r.state = 'ready'
JOIN role_user_relations AS ur ON ur.role_id = r.id AND ur.user_id = @user_id
JOIN permissions AS p ON p.role_id = r.id AND p.entity_type = 'scope_admin' AND p.all_fields
GROUP BY r.scope_type, r.scope_id;
