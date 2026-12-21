-- name: CreateResourcePolicy :one
INSERT INTO resource_policies (
    name, default_for_unspecified, has_pending_resource_limit,
    max_concurrent_sessions, max_concurrent_sftp_sessions, max_containers_per_session,
    max_pending_session_count, max_tier, allow_sudo,
    container_uid_min, container_uid_max, max_session_count_per_model_session,
    max_customized_image_count, max_concurrent_logins, max_network_count
)
VALUES (
    @name, @default_for_unspecified,
    @has_pending_resource_limit, sqlc.narg(max_concurrent_sessions)::integer,
    sqlc.narg(max_concurrent_sftp_sessions)::integer, sqlc.narg(max_containers_per_session)::integer,
    sqlc.narg(max_pending_session_count)::integer, sqlc.narg(max_tier)::integer,
    sqlc.narg(allow_sudo)::boolean, sqlc.narg(container_uid_min)::integer,
    sqlc.narg(container_uid_max)::integer, sqlc.narg(max_session_count_per_model_session)::integer,
    sqlc.narg(max_customized_image_count)::integer, sqlc.narg(max_concurrent_logins)::integer,
    sqlc.narg(max_network_count)::integer
)
RETURNING id, name, default_for_unspecified, is_user_default, is_project_default,
    has_pending_resource_limit, max_concurrent_sessions, max_concurrent_sftp_sessions,
    max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max,
    max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins,
    max_network_count, created_at, updated_at;

-- name: GetResourcePolicy :one
SELECT id, name, default_for_unspecified, is_user_default, is_project_default,
    has_pending_resource_limit, max_concurrent_sessions, max_concurrent_sftp_sessions,
    max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max,
    max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins,
    max_network_count, created_at, updated_at
FROM resource_policies
WHERE id = @id;

-- name: LockResourcePolicy :one
SELECT id, name, default_for_unspecified, is_user_default, is_project_default,
    has_pending_resource_limit, max_concurrent_sessions, max_concurrent_sftp_sessions,
    max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max,
    max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins,
    max_network_count, created_at, updated_at
FROM resource_policies
WHERE id = @id
FOR UPDATE;

-- name: UpdateResourcePolicy :one
UPDATE resource_policies
SET default_for_unspecified = COALESCE(sqlc.narg(default_for_unspecified)::varchar, default_for_unspecified),
    is_user_default = COALESCE(sqlc.narg(is_user_default)::boolean, is_user_default),
    is_project_default = COALESCE(sqlc.narg(is_project_default)::boolean, is_project_default),
    has_pending_resource_limit = COALESCE(sqlc.narg(has_pending_resource_limit)::boolean, has_pending_resource_limit),
    max_concurrent_sessions = CASE WHEN @set_max_concurrent_sessions::boolean THEN sqlc.narg(max_concurrent_sessions)::integer ELSE max_concurrent_sessions END,
    max_concurrent_sftp_sessions = CASE WHEN @set_max_concurrent_sftp_sessions::boolean THEN sqlc.narg(max_concurrent_sftp_sessions)::integer ELSE max_concurrent_sftp_sessions END,
    max_containers_per_session = CASE WHEN @set_max_containers_per_session::boolean THEN sqlc.narg(max_containers_per_session)::integer ELSE max_containers_per_session END,
    max_pending_session_count = CASE WHEN @set_max_pending_session_count::boolean THEN sqlc.narg(max_pending_session_count)::integer ELSE max_pending_session_count END,
    max_tier = CASE WHEN @set_max_tier::boolean THEN sqlc.narg(max_tier)::integer ELSE max_tier END,
    allow_sudo = CASE WHEN @set_allow_sudo::boolean THEN sqlc.narg(allow_sudo)::boolean ELSE allow_sudo END,
    container_uid_min = CASE WHEN @set_container_uid_min::boolean THEN sqlc.narg(container_uid_min)::integer ELSE container_uid_min END,
    container_uid_max = CASE WHEN @set_container_uid_max::boolean THEN sqlc.narg(container_uid_max)::integer ELSE container_uid_max END,
    max_session_count_per_model_session = CASE WHEN @set_max_session_count_per_model_session::boolean THEN sqlc.narg(max_session_count_per_model_session)::integer ELSE max_session_count_per_model_session END,
    max_customized_image_count = CASE WHEN @set_max_customized_image_count::boolean THEN sqlc.narg(max_customized_image_count)::integer ELSE max_customized_image_count END,
    max_concurrent_logins = CASE WHEN @set_max_concurrent_logins::boolean THEN sqlc.narg(max_concurrent_logins)::integer ELSE max_concurrent_logins END,
    max_network_count = CASE WHEN @set_max_network_count::boolean THEN sqlc.narg(max_network_count)::integer ELSE max_network_count END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, default_for_unspecified, is_user_default, is_project_default,
    has_pending_resource_limit, max_concurrent_sessions, max_concurrent_sftp_sessions,
    max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max,
    max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins,
    max_network_count, created_at, updated_at;

-- name: LockResourcePolicyDefault :exec
SELECT pg_advisory_xact_lock(@key::bigint);

-- name: ClearUserDefaultResourcePolicy :many
UPDATE resource_policies
SET is_user_default = false,
    updated_at = now()
WHERE is_user_default AND id <> @except_id
RETURNING id;

-- name: ClearProjectDefaultResourcePolicy :many
UPDATE resource_policies
SET is_project_default = false,
    updated_at = now()
WHERE is_project_default AND id <> @except_id
RETURNING id;

-- name: PurgeResourcePolicy :execrows
DELETE FROM resource_policies
WHERE id = @id;

-- name: ListResourcePolicySlots :many
-- A slot of a policy with its slot name, in the order of the slot types. The quantity is text
-- without trailing zeros, and empty with `unlimited` set for no limit.
SELECT s.resource_policy_id, t.slot_name, s.limit_type,
    COALESCE(trim_scale(s.quantity)::text, '')::text AS quantity, (s.quantity IS NULL)::boolean AS unlimited
FROM resource_policy_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.resource_policy_id = ANY(@ids::uuid[])
ORDER BY s.resource_policy_id, s.limit_type, t.rank, t.slot_name;

-- name: DeleteResourcePolicySlots :exec
DELETE FROM resource_policy_slots
WHERE resource_policy_id = @resource_policy_id AND limit_type = @limit_type;

-- name: InsertResourcePolicySlot :execrows
-- Writes the row of one slot. A name that is not a resource slot type writes no row, so the
-- caller checks the count. A null quantity is no limit.
INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity)
SELECT @resource_policy_id::uuid, t.id, @limit_type::varchar, (sqlc.narg(quantity)::text)::numeric
FROM resource_slot_types t
WHERE t.slot_name = @slot_name;

-- name: ResourcePolicyInUse :one
SELECT EXISTS (SELECT 1 FROM users x WHERE x.resource_policy_id = @id)
    OR EXISTS (SELECT 1 FROM projects x WHERE x.resource_policy_id = @id)
    OR EXISTS (SELECT 1 FROM domains x WHERE x.resource_policy_id = @id)
    OR EXISTS (SELECT 1 FROM user_resource_group_assignments x WHERE x.resource_policy_id = @id)
    OR EXISTS (SELECT 1 FROM project_resource_group_assignments x WHERE x.resource_policy_id = @id)
    OR EXISTS (SELECT 1 FROM domain_resource_group_assignments x WHERE x.resource_policy_id = @id);

-- name: ListUsersOfScopePolicies :many
SELECT id FROM users WHERE resource_policy_id IN (
    SELECT resource_policy_id FROM users WHERE id = ANY(@user_ids::uuid[])
    UNION SELECT resource_policy_id FROM projects WHERE id = ANY(@project_ids::uuid[])
    UNION SELECT resource_policy_id FROM domains WHERE id = ANY(@domain_ids::uuid[]))
ORDER BY id LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: ListProjectsOfScopePolicies :many
SELECT id FROM projects WHERE resource_policy_id IN (
    SELECT resource_policy_id FROM users WHERE id = ANY(@user_ids::uuid[])
    UNION SELECT resource_policy_id FROM projects WHERE id = ANY(@project_ids::uuid[])
    UNION SELECT resource_policy_id FROM domains WHERE id = ANY(@domain_ids::uuid[]))
ORDER BY id LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: ListDomainsOfScopePolicies :many
SELECT id FROM domains WHERE resource_policy_id IN (
    SELECT resource_policy_id FROM users WHERE id = ANY(@user_ids::uuid[])
    UNION SELECT resource_policy_id FROM projects WHERE id = ANY(@project_ids::uuid[])
    UNION SELECT resource_policy_id FROM domains WHERE id = ANY(@domain_ids::uuid[]))
ORDER BY id LIMIT sqlc.arg(page_limit)::int OFFSET sqlc.arg(page_offset)::int;

-- name: ResourcePolicyIsDefault :one
SELECT EXISTS (SELECT 1 FROM resource_policies WHERE id = @id AND (is_user_default OR is_project_default))::boolean;
