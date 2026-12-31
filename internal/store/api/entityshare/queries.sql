-- name: GetEntityShare :one
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE id = @id;

-- name: LockEntityShare :one
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE id = @id
FOR UPDATE;

-- name: LockLiveShareOfRecipient :many
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE recipient_entity_type = @recipient_type AND recipient_entity_id = @recipient_id
  AND target_entity_type = @target_type AND target_entity_id = @target_id
  AND status IN ('pending', 'accepted')
FOR UPDATE;

-- Email addresses compare in lower case. The share of the very address comes first: a database
-- may hold live shares of addresses that differ only in case.
-- name: LockLiveShareOfEmail :many
SELECT id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
       target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at
FROM entity_shares
WHERE lower(recipient_email::text) = lower(@recipient_email::text)
  AND target_entity_type = @target_type AND target_entity_id = @target_id
  AND status IN ('pending', 'accepted')
ORDER BY recipient_email::text <> @recipient_email::text, id
FOR UPDATE;

-- The key of the email address, held to the end of the transaction (user.EmailLockKey).
-- name: LockEmailKey :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: LockUserRow :many
SELECT id FROM users WHERE id = @id FOR SHARE;

-- Whether the user is the recipient of a share offered to the email address: its email is the
-- address in lower case, verified and owned by it, and no other account has it
-- (ix_users_lower_email).
-- name: SelectEmailRecipient :many
SELECT (u.email_verified AND u.email_ownership_verified AND lower(u.email::text) = lower(@email::text) AND NOT EXISTS (
    SELECT 1 FROM users o WHERE lower(o.email::text) = lower(@email::text) AND o.id <> u.id
))::boolean AS is_recipient
FROM users u
WHERE u.id = @id;

-- A share offered to an email address becomes the share of the user that accepts it.
-- name: ClaimEntityShare :one
UPDATE entity_shares
SET recipient_entity_type = 'user', recipient_entity_id = @user_id::uuid, recipient_email = NULL, updated_at = now()
WHERE id = @id
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: InsertEntityShare :one
INSERT INTO entity_shares (id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
                           target_entity_type, target_entity_id, permission_cap, expires_at)
VALUES (@id, @sharer_user_id, @recipient_entity_type, @recipient_entity_id, @recipient_email,
        @target_entity_type, @target_entity_id, @permission_cap, @expires_at)
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: ReplaceEntityShareOffer :one
UPDATE entity_shares
SET sharer_user_id = @sharer_user_id, permission_cap = @permission_cap,
    expires_at = CASE WHEN status = 'accepted' THEN NULL ELSE @expires_at::timestamptz END, updated_at = now()
WHERE id = @id
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: SetEntityShareStatus :one
UPDATE entity_shares
SET status = @status::varchar, expires_at = CASE WHEN @status::varchar = 'accepted' THEN NULL ELSE expires_at END, updated_at = now()
WHERE id = @id
RETURNING id, sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
          target_entity_type, target_entity_id, permission_cap, expires_at, status, created_at, updated_at;

-- name: SelectProjectType :one
SELECT type FROM projects WHERE id = @id;

-- name: SelectPersonalProject :one
SELECT id FROM projects WHERE creator_id = @user_id AND type = 'personal';

-- name: LockSharedDeployment :many
-- A purge of the deployment deletes this row, so it waits for the offer and sees its share.
SELECT id FROM deployments WHERE id = @id FOR SHARE;

-- name: LockSharedIngress :many
-- A request to delete the ingress and its purge lock this row, so they wait for the offer and
-- the purge sees its share.
SELECT (desired_state IS NOT DISTINCT FROM 'purged')::boolean AS purged FROM ingresses WHERE id = @id FOR SHARE;

-- name: SelectEntityNode :one
SELECT id FROM virtual_entities WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: SelectOwnerOf :one
SELECT EXISTS (
    SELECT 1
    FROM entity_memberships em
    JOIN virtual_entities scope ON scope.id = em.virtual_entity_id
    JOIN virtual_entities member ON member.id = em.member_entity_id
    WHERE scope.entity_type = @scope_type AND scope.entity_id = @scope_id
      AND member.entity_type = @target_type AND member.entity_id = @target_id
      AND NOT em.capped
) AS owns;

-- name: SelectUserEmail :one
SELECT email FROM users WHERE id = @id;

-- name: LockOwnEdge :many
SELECT NOT em.capped AS owns
FROM entity_memberships em
JOIN virtual_entities scope ON scope.id = em.virtual_entity_id
JOIN virtual_entities member ON member.id = em.member_entity_id
WHERE scope.entity_type = @scope_type AND scope.entity_id = @scope_id
  AND member.entity_type = @target_type AND member.entity_id = @target_id
FOR UPDATE OF em;

-- name: SelectIngressTargetNames :many
-- What names the ingresses of a page of shares: the name of the session or the deployment, and
-- the app or the port of the backend. An ingress whose deletion is wanted gives no row.
SELECT i.id::uuid AS id, COALESCE(s.name, d.name)::text AS target_name, b.app_name, b.port
FROM ingresses i
JOIN ingress_backends b ON b.ingress_id = i.id
LEFT JOIN sessions s ON i.entity_type = 'session' AND s.id = i.entity_id
LEFT JOIN deployments d ON i.entity_type = 'deployment' AND d.id = i.entity_id
WHERE i.id = ANY(@ids::uuid[]) AND i.desired_state IS NULL AND COALESCE(s.name, d.name) IS NOT NULL;

-- name: SelectTargetNames :many
-- The names of the targets of a page of shares. A type that no branch names, a soft-deleted or
-- purged target, and a row being purged give no row.
WITH pairs AS (
    SELECT DISTINCT unnest(@entity_types::text[]) AS entity_type, unnest(@entity_ids::uuid[]) AS entity_id
)
SELECT 'agent'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM agents t JOIN pairs p ON p.entity_type = 'agent' AND p.entity_id = t.id
UNION ALL
SELECT 'app_config_definition'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM app_config_definitions t JOIN pairs p ON p.entity_type = 'app_config_definition' AND p.entity_id = t.id
UNION ALL
SELECT 'artifact_registry'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM artifact_registries t JOIN pairs p ON p.entity_type = 'artifact_registry' AND p.entity_id = t.id
UNION ALL
SELECT 'artifact_storage'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM artifact_storages t JOIN pairs p ON p.entity_type = 'artifact_storage' AND p.entity_id = t.id
UNION ALL
SELECT 'artifact'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM artifacts t JOIN pairs p ON p.entity_type = 'artifact' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'auth_provider'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM auth_providers t JOIN pairs p ON p.entity_type = 'auth_provider' AND p.entity_id = t.id
UNION ALL
SELECT 'container_registry'::text AS entity_type, t.id::uuid AS entity_id, t.registry_name::text AS name
FROM container_registries t JOIN pairs p ON p.entity_type = 'container_registry' AND p.entity_id = t.id
WHERE t.state <> 'purging'
UNION ALL
SELECT 'container_registry_namespace'::text AS entity_type, t.id::uuid AS entity_id, t.namespace::text AS name
FROM container_registry_namespaces t JOIN pairs p ON p.entity_type = 'container_registry_namespace' AND p.entity_id = t.id
WHERE t.state <> 'purging'
UNION ALL
SELECT 'credential'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM credentials t JOIN pairs p ON p.entity_type = 'credential' AND p.entity_id = t.id
WHERE t.state <> 'purging'
UNION ALL
SELECT 'deployment_group'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM deployment_groups t JOIN pairs p ON p.entity_type = 'deployment_group' AND p.entity_id = t.id
UNION ALL
SELECT 'deployment_preset'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM deployment_revision_presets t JOIN pairs p ON p.entity_type = 'deployment_preset' AND p.entity_id = t.id
UNION ALL
SELECT 'device_model'::text AS entity_type, t.id::uuid AS entity_id, t.display_name::text AS name
FROM device_models t JOIN pairs p ON p.entity_type = 'device_model' AND p.entity_id = t.id
UNION ALL
SELECT 'deployment'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM deployments t JOIN pairs p ON p.entity_type = 'deployment' AND p.entity_id = t.id
UNION ALL
SELECT 'domain'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM domains t JOIN pairs p ON p.entity_type = 'domain' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'execution_environment'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM execution_environments t JOIN pairs p ON p.entity_type = 'execution_environment' AND p.entity_id = t.id
UNION ALL
SELECT 'idle_checker'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM idle_checkers t JOIN pairs p ON p.entity_type = 'idle_checker' AND p.entity_id = t.id
UNION ALL
SELECT 'image'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM images t JOIN pairs p ON p.entity_type = 'image' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'ingress_gateway_group'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM ingress_gateway_groups t JOIN pairs p ON p.entity_type = 'ingress_gateway_group' AND p.entity_id = t.id
UNION ALL
SELECT 'login_client_type'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM login_client_types t JOIN pairs p ON p.entity_type = 'login_client_type' AND p.entity_id = t.id
UNION ALL
SELECT 'model_card'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM model_cards t JOIN pairs p ON p.entity_type = 'model_card' AND p.entity_id = t.id
UNION ALL
SELECT 'network'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM networks t JOIN pairs p ON p.entity_type = 'network' AND p.entity_id = t.id
WHERE t.state <> 'purging'
UNION ALL
SELECT 'notification_channel'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM notification_channels t JOIN pairs p ON p.entity_type = 'notification_channel' AND p.entity_id = t.id
UNION ALL
SELECT 'notification_rule'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM notification_rules t JOIN pairs p ON p.entity_type = 'notification_rule' AND p.entity_id = t.id
UNION ALL
SELECT 'project'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM projects t JOIN pairs p ON p.entity_type = 'project' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'resource_group'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM resource_groups t JOIN pairs p ON p.entity_type = 'resource_group' AND p.entity_id = t.id
UNION ALL
SELECT 'resource_policy'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM resource_policies t JOIN pairs p ON p.entity_type = 'resource_policy' AND p.entity_id = t.id
UNION ALL
SELECT 'resource_preset'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM resource_presets t JOIN pairs p ON p.entity_type = 'resource_preset' AND p.entity_id = t.id
UNION ALL
SELECT 'role_preset'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM role_presets t JOIN pairs p ON p.entity_type = 'role_preset' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'role'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM roles t JOIN pairs p ON p.entity_type = 'role' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'runtime_variant_preset'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM runtime_variant_presets t JOIN pairs p ON p.entity_type = 'runtime_variant_preset' AND p.entity_id = t.id
UNION ALL
SELECT 'runtime_variant'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM runtime_variants t JOIN pairs p ON p.entity_type = 'runtime_variant' AND p.entity_id = t.id
UNION ALL
SELECT 'resource_slot_type'::text AS entity_type, t.id::uuid AS entity_id, t.slot_name::text AS name
FROM resource_slot_types t JOIN pairs p ON p.entity_type = 'resource_slot_type' AND p.entity_id = t.id
UNION ALL
SELECT 'scheduling_profile'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM scheduling_profiles t JOIN pairs p ON p.entity_type = 'scheduling_profile' AND p.entity_id = t.id
UNION ALL
SELECT 'session_profile'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM session_profiles t JOIN pairs p ON p.entity_type = 'session_profile' AND p.entity_id = t.id
UNION ALL
SELECT 'recipe'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM recipes t JOIN pairs p ON p.entity_type = 'recipe' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'session_template'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM session_templates t JOIN pairs p ON p.entity_type = 'session_template' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'session'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM sessions t JOIN pairs p ON p.entity_type = 'session' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_backend'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM storage_backends t JOIN pairs p ON p.entity_type = 'storage_backend' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_group'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM storage_groups t JOIN pairs p ON p.entity_type = 'storage_group' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_namespace'::text AS entity_type, t.id::uuid AS entity_id, t.namespace::text AS name
FROM storage_namespaces t JOIN pairs p ON p.entity_type = 'storage_namespace' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_policy'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM storage_policies t JOIN pairs p ON p.entity_type = 'storage_policy' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_profile'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM storage_profiles t JOIN pairs p ON p.entity_type = 'storage_profile' AND p.entity_id = t.id
UNION ALL
SELECT 'storage_volume'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM storage_volumes t JOIN pairs p ON p.entity_type = 'storage_volume' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'user'::text AS entity_type, t.id::uuid AS entity_id, t.username::text AS name
FROM users t JOIN pairs p ON p.entity_type = 'user' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL
UNION ALL
SELECT 'vfolder'::text AS entity_type, t.id::uuid AS entity_id, t.name::text AS name
FROM vfolders t JOIN pairs p ON p.entity_type = 'vfolder' AND p.entity_id = t.id
WHERE t.deleted_at IS NULL;
