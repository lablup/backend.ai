-- name: LockPermissionRole :one
-- The role that owns permissions, locked while its permission list changes.
SELECT id, state, source, updated_at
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

-- name: HeldPermissionBits :one
-- The operations the ready roles of a scope, held by a user, give on an entity type.
SELECT COALESCE(bit_or(p.permission), 0)::int AS bits
FROM roles AS r
JOIN role_user_relations AS ur ON ur.role_id = r.id
JOIN permissions AS p ON p.role_id = r.id
WHERE r.scope_type = @scope_type
  AND r.scope_id = @scope_id
  AND r.state = 'ready'
  AND ur.user_id = @user_id
  AND p.entity_type = @entity_type
  AND p.all_fields;
