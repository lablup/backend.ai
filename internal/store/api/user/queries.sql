-- name: CreateUser :one
INSERT INTO users (domain_id, username, email, password, need_password_change, role, is_active, email_verified,
                   email_ownership_verified, full_name, description, integration_name, allowed_client_ips,
                   resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id,
                   container_uid, container_main_gid, state, sudo_session_enabled)
VALUES (
    @domain_id, @username, @email, sqlc.narg(password), @need_password_change, @role, @is_active, @email_verified,
    @email_ownership_verified, sqlc.narg(full_name), sqlc.narg(description), sqlc.narg(integration_name), sqlc.narg(allowed_client_ips)::cidr[],
    COALESCE(sqlc.narg(resource_policy_id)::uuid, (SELECT rp.id FROM resource_policies rp WHERE rp.is_user_default)),
    COALESCE(sqlc.narg(storage_policy_id)::uuid, (SELECT sp.id FROM storage_policies sp WHERE sp.is_user_default)),
    sqlc.narg(storage_profile_id), sqlc.narg(session_profile_id),
    sqlc.narg(container_uid), sqlc.narg(container_main_gid), @state, false)
RETURNING id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at;

-- name: GetUser :one
SELECT id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at
FROM users
WHERE id = @id;

-- name: ListUsersByID :many
SELECT id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at
FROM users
WHERE id = ANY(@ids::uuid[]);

-- name: LockUser :one
SELECT id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at
FROM users
WHERE id = @id
FOR UPDATE;

-- email_ownership_verified is the value the caller decided under the row lock of LockUser.
-- name: UpdateUser :one
UPDATE users
SET username = COALESCE(sqlc.narg(username)::varchar, username),
    email = COALESCE(sqlc.narg(email)::varchar, email),
    email_ownership_verified = COALESCE(sqlc.narg(email_ownership_verified)::boolean, email_ownership_verified),
    password = COALESCE(sqlc.narg(password)::varchar, password),
    password_changed_at = CASE WHEN sqlc.narg(password)::varchar IS NULL THEN password_changed_at ELSE now() END,
    need_password_change = COALESCE(sqlc.narg(need_password_change)::boolean, need_password_change),
    role = COALESCE(sqlc.narg(role)::varchar, role),
    is_active = COALESCE(sqlc.narg(is_active)::boolean, is_active),
    email_verified = COALESCE(sqlc.narg(email_verified)::boolean, email_verified),
    full_name = CASE WHEN @clear_full_name::boolean THEN NULL ELSE COALESCE(sqlc.narg(full_name)::varchar, full_name) END,
    description = CASE WHEN @clear_description::boolean THEN NULL ELSE COALESCE(sqlc.narg(description)::varchar, description) END,
    integration_name = CASE WHEN @clear_integration_name::boolean THEN NULL ELSE COALESCE(sqlc.narg(integration_name)::varchar, integration_name) END,
    allowed_client_ips = CASE WHEN @clear_allowed_client_ips::boolean THEN NULL ELSE COALESCE(sqlc.narg(allowed_client_ips)::cidr[], allowed_client_ips) END,
    resource_policy_id = COALESCE(sqlc.narg(resource_policy_id)::uuid, resource_policy_id),
    storage_policy_id = COALESCE(sqlc.narg(storage_policy_id)::uuid, storage_policy_id),
    storage_profile_id = CASE WHEN @clear_storage_profile::boolean THEN NULL ELSE COALESCE(sqlc.narg(storage_profile_id)::uuid, storage_profile_id) END,
    session_profile_id = CASE WHEN @clear_session_profile::boolean THEN NULL ELSE COALESCE(sqlc.narg(session_profile_id)::uuid, session_profile_id) END,
    container_uid = CASE WHEN @clear_container_uid::boolean THEN NULL ELSE COALESCE(sqlc.narg(container_uid)::integer, container_uid) END,
    container_main_gid = CASE WHEN @clear_container_main_gid::boolean THEN NULL ELSE COALESCE(sqlc.narg(container_main_gid)::integer, container_main_gid) END,
    updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL
RETURNING id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at;

-- name: SoftDeleteUser :one
UPDATE users
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL
RETURNING id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at;

-- name: RestoreUser :one
UPDATE users
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE users.id = @id AND state = 'deleted' AND desired_state IS NULL
  AND EXISTS (SELECT 1 FROM domains d WHERE d.id = users.domain_id AND d.state = 'ready')
RETURNING id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at;

-- name: RequestPurgeUser :one
UPDATE users
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, username, email, password, need_password_change, password_changed_at, full_name, description, integration_name, role, domain_id, resource_policy_id, storage_policy_id, storage_profile_id, session_profile_id, is_active, email_verified, email_ownership_verified, allowed_client_ips, totp_activated, totp_activated_at, container_uid, container_main_gid, desired_state, state, created_at, updated_at;

-- name: DomainIsReady :one
SELECT EXISTS (SELECT 1 FROM domains WHERE id = @id AND state = 'ready');

-- name: DomainState :one
SELECT state
FROM domains
WHERE id = @id
FOR SHARE;

-- name: CreatePersonalProject :one
INSERT INTO projects (domain_id, name, type, creator_id, resource_policy_id, storage_policy_id, state, total_resource_slots, allowed_vfolder_hosts)
VALUES (
    @domain_id, @name, 'personal', @creator_id,
    (SELECT rp.id FROM resource_policies rp WHERE rp.is_project_default),
    (SELECT sp.id FROM storage_policies sp WHERE sp.is_project_default), 'ready', '{}', '{}')
RETURNING id;

-- name: PersonalNamesTaken :many
SELECT name
FROM projects
WHERE domain_id = @domain_id AND (name = @base::text OR starts_with(name, @base::text || '-'));

-- name: GetProjectPolicies :one
SELECT resource_policy_id, storage_policy_id
FROM projects
WHERE id = @id;

-- name: ListProjectsToJoin :many
SELECT id, domain_id, type, state
FROM projects
WHERE id = ANY(@ids::uuid[])
ORDER BY id
FOR SHARE;

-- name: ListModelStoreProjects :many
SELECT id
FROM projects
WHERE domain_id = @domain_id AND type = 'model-store' AND state = 'ready'
ORDER BY id
FOR SHARE;

-- name: DeleteUserLoginSessions :exec
DELETE FROM login_sessions
WHERE user_id = @user_id;

-- name: ListUsersOfProjects :many
SELECT DISTINCT uv.entity_id AS user_id
FROM virtual_entities pv
JOIN entity_memberships m ON m.virtual_entity_id = pv.id
JOIN virtual_entities uv ON uv.id = m.member_entity_id
WHERE pv.entity_type = 'project' AND pv.entity_id = ANY(@project_ids::uuid[]) AND uv.entity_type = 'user';

-- name: ListUserResourceGroupAssignmentsOf :many
SELECT user_id, resource_group_id, resource_policy_id, session_profile_id, created_at, updated_at
FROM user_resource_group_assignments
WHERE user_id = ANY(@ids::uuid[])
ORDER BY user_id, resource_group_id;

-- name: DeleteLoginFailures :exec
DELETE FROM login_failures
WHERE (kind = 'credential' AND login_name IN (SELECT left(lower(normalize(n, NFKC)), 256) FROM unnest(@names::text[]) AS n)) OR user_id = @user_id::uuid;
