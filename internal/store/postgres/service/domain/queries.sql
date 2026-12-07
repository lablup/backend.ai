-- name: CreateDomain :one
INSERT INTO domains (
    name, description, is_active, status, is_default, total_resource_slots,
    allowed_vfolder_hosts, allowed_docker_registries, dotfiles, desired_state, state
)
VALUES (
    @name, sqlc.narg(description), @is_active, @status, false, @total_resource_slots,
    @allowed_vfolder_hosts, @allowed_docker_registries, @dotfiles, @desired_state, @state
)
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: GetDomain :one
SELECT id, name, description, is_default, desired_state, state, created_at, updated_at
FROM domains
WHERE id = @id;

-- name: UpdateDomain :one
UPDATE domains
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    updated_at = now()
WHERE id = @id AND desired_state <> 'purged'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: SoftDeleteDomain :one
UPDATE domains
SET desired_state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND desired_state = 'ready'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: RestoreDomain :one
UPDATE domains
SET desired_state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND desired_state = 'deleted'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: PurgeDomain :one
UPDATE domains
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND desired_state = 'deleted'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;
