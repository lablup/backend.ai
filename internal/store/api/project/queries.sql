-- name: CreateProject :one
INSERT INTO projects (domain_id, name, description, integration_name, type, creator_id,
                      resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, state, total_resource_slots, allowed_vfolder_hosts)
VALUES (
    @domain_id, @name, sqlc.narg(description), sqlc.narg(integration_name), @type, sqlc.narg(creator_id),
    COALESCE(sqlc.narg(resource_policy_id)::uuid, (SELECT rp.id FROM resource_policies rp WHERE rp.is_project_default)),
    COALESCE(sqlc.narg(storage_policy_id)::uuid, (SELECT sp.id FROM storage_policies sp WHERE sp.is_project_default)),
    sqlc.narg(storage_profile_id), sqlc.narg(session_profile_id), @state, '{}', '{}')
RETURNING id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
          storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at;

-- name: GetProject :one
SELECT id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
       storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at
FROM projects
WHERE id = @id;

-- name: ListProjectsByID :many
SELECT id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
       storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at
FROM projects
WHERE id = ANY(@ids::uuid[]);

-- name: LockProject :one
SELECT id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
       storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at
FROM projects
WHERE id = @id
FOR UPDATE;

-- name: UpdateProject :one
UPDATE projects
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE WHEN @clear_description::boolean THEN NULL ELSE COALESCE(sqlc.narg(description)::varchar, description) END,
    integration_name = CASE WHEN @clear_integration_name::boolean THEN NULL ELSE COALESCE(sqlc.narg(integration_name)::varchar, integration_name) END,
    resource_policy_id = CASE WHEN @clear_resource_policy::boolean THEN NULL ELSE COALESCE(sqlc.narg(resource_policy_id)::uuid, resource_policy_id) END,
    storage_policy_id = CASE WHEN @clear_storage_policy::boolean THEN NULL ELSE COALESCE(sqlc.narg(storage_policy_id)::uuid, storage_policy_id) END,
    storage_profile_id = CASE WHEN @clear_storage_profile::boolean THEN NULL ELSE COALESCE(sqlc.narg(storage_profile_id)::uuid, storage_profile_id) END,
    session_profile_id = CASE WHEN @clear_session_profile::boolean THEN NULL ELSE COALESCE(sqlc.narg(session_profile_id)::uuid, session_profile_id) END,
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
          storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at;

-- name: SoftDeleteProject :one
UPDATE projects
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL AND type <> 'personal'
RETURNING id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
          storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at;

-- name: RestoreProject :one
UPDATE projects
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE projects.id = @id AND state = 'deleted' AND desired_state IS NULL
  AND EXISTS (SELECT 1 FROM domains d WHERE d.id = projects.domain_id AND d.state = 'ready')
RETURNING id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
          storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at;

-- name: RequestPurgeProject :one
UPDATE projects
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL AND NOT (type = 'personal' AND creator_id IS NOT NULL)
RETURNING id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
          storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at;

-- name: DomainIsReady :one
SELECT EXISTS (SELECT 1 FROM domains WHERE id = @id AND state = 'ready');

-- name: DomainState :one
SELECT state
FROM domains
WHERE id = @id
FOR SHARE;

-- name: LockDomainState :one
-- DomainState with the lock that a create of a model-store project holds: it excludes the
-- FOR SHARE of a user create and not the FOR KEY SHARE of a foreign key check.
SELECT state
FROM domains
WHERE id = @id
FOR NO KEY UPDATE;

-- name: ListLiveUsersOfDomain :many
-- The users of the domain that are not deleted.
SELECT id
FROM users
WHERE domain_id = @domain_id AND state = 'ready' AND desired_state IS NULL
ORDER BY id;

-- name: ListUsersOfDomain :many
SELECT u.id
FROM users u
WHERE u.id = ANY(@ids::uuid[]) AND u.domain_id = @domain_id
ORDER BY u.id;

-- name: GetProjectShared :one
-- The columns of GetProject, read with FOR SHARE.
SELECT id, name, description, integration_name, type, domain_id, creator_id, resource_policy_id,
       storage_policy_id, storage_profile_id, session_profile_id, desired_state, state, created_at, updated_at
FROM projects
WHERE id = @id
FOR SHARE;

-- name: ListProjectsOfUsers :many
SELECT DISTINCT pv.entity_id AS project_id
FROM virtual_entities uv
JOIN entity_memberships m ON m.member_entity_id = uv.id
JOIN virtual_entities pv ON pv.id = m.virtual_entity_id
WHERE uv.entity_type = 'user' AND uv.entity_id = ANY(@user_ids::uuid[]) AND pv.entity_type = 'project';

-- name: ListProjectResourceGroupAssignmentsOf :many
SELECT project_id, resource_group_id, resource_policy_id, session_profile_id, created_at, updated_at
FROM project_resource_group_assignments
WHERE project_id = ANY(@ids::uuid[])
ORDER BY project_id, resource_group_id;

-- name: ListCurrentRevisionsOfDeployments :many
SELECT d.id, rg.current_revision_id
FROM deployments d
JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = ANY(@ids::uuid[]) AND rg.current_revision_id IS NOT NULL;
