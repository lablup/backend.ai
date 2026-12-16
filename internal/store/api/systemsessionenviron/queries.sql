-- name: CreateSystemSessionEnviron :one
INSERT INTO system_session_environ (key, value_source, scope_type, scope_id, state)
VALUES (@key, @value_source, @scope_type, @scope_id, 'ready')
RETURNING id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at;

-- name: GetSystemSessionEnviron :one
SELECT id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at
FROM system_session_environ
WHERE id = @id;

-- name: LockSystemSessionEnviron :one
SELECT id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at
FROM system_session_environ
WHERE id = @id
FOR UPDATE;

-- name: UpdateSystemSessionEnvironKey :one
UPDATE system_session_environ
SET key = @key, updated_at = now()
WHERE id = @id
RETURNING id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at;

-- name: SoftDeleteSystemSessionEnviron :one
UPDATE system_session_environ
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at;

-- name: RestoreSystemSessionEnviron :one
UPDATE system_session_environ
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted'
RETURNING id, key, value_source, scope_type, scope_id, state, created_at, updated_at, deleted_at;

-- name: DeleteSystemSessionEnviron :execrows
DELETE FROM system_session_environ WHERE id = @id;

-- name: DomainState :one
SELECT state FROM domains WHERE id = @id FOR SHARE;

-- name: ProjectState :one
SELECT state FROM projects WHERE id = @id FOR SHARE;
