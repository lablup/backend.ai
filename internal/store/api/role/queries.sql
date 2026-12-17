-- name: CreateRole :one
INSERT INTO roles (name, description, source, state, auto_assign, scope_type, scope_id)
VALUES (@name, sqlc.narg(description), 'custom', 'ready', @auto_assign, @scope_type, @scope_id)
RETURNING id, name, description, source, state, auto_assign, scope_type, scope_id, role_preset_id, created_at, updated_at;

-- name: GetRole :one
SELECT id, name, description, source, state, auto_assign, scope_type, scope_id, role_preset_id, created_at, updated_at
FROM roles
WHERE id = @id;

-- name: LockRole :one
SELECT id, name, description, source, state, auto_assign, scope_type, scope_id, role_preset_id, created_at, updated_at
FROM roles
WHERE id = @id
FOR UPDATE;

-- name: UpdateRole :one
UPDATE roles
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    auto_assign = COALESCE(sqlc.narg(auto_assign)::boolean, auto_assign),
    updated_at = now()
WHERE id = @id AND source = 'custom'
RETURNING id, name, description, source, state, auto_assign, scope_type, scope_id, role_preset_id, created_at, updated_at;

-- name: SoftDeleteRole :one
UPDATE roles
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND source = 'custom'
RETURNING id;

-- name: RestoreRole :one
UPDATE roles
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted' AND source = 'custom'
RETURNING id;

-- name: DeleteRole :execrows
DELETE FROM roles
WHERE id = @id AND state = 'deleted' AND source = 'custom';

-- name: RoleScopeState :one
-- The state of the scope that owns a role: a domain, a project or a user.
SELECT d.state FROM domains d WHERE d.id = @scope_id::uuid AND @scope_type::text = 'domain'
UNION ALL
SELECT p.state FROM projects p WHERE p.id = @scope_id::uuid AND @scope_type::text = 'project'
UNION ALL
SELECT u.state FROM users u WHERE u.id = @scope_id::uuid AND @scope_type::text = 'user';

-- name: UserState :one
SELECT state FROM users WHERE id = @id;

-- name: GrantRoleUser :one
INSERT INTO role_user_relations (user_id, role_id, granted_by)
VALUES (@user_id, @role_id, sqlc.narg(granted_by))
ON CONFLICT (user_id, role_id) DO NOTHING
RETURNING granted_at;

-- name: RevokeRoleUser :execrows
DELETE FROM role_user_relations
WHERE user_id = @user_id AND role_id = @role_id;

-- name: GetRoleUser :one
SELECT user_id, role_id, granted_by, granted_at
FROM role_user_relations
WHERE user_id = @user_id AND role_id = @role_id;

-- name: ListRolesOfPresets :many
SELECT id FROM roles WHERE role_preset_id = ANY(@preset_ids::uuid[]);

-- name: ListPresetsOfScopes :many
SELECT DISTINCT role_preset_id FROM roles WHERE role_preset_id IS NOT NULL AND scope_id = ANY(@scope_ids::uuid[])
ORDER BY role_preset_id LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;
