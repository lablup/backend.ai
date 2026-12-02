-- name: InsertGraphNode :many
INSERT INTO virtual_entities (entity_type, entity_id)
VALUES (@entity_type, @entity_id)
ON CONFLICT (entity_type, entity_id) DO NOTHING
RETURNING id;

-- name: InsertGraphSelfOwn :exec
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
VALUES (@node_id, @node_id, false)
ON CONFLICT DO NOTHING;

-- name: InsertGraphSelfGovern :exec
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
VALUES (@node_id, @node_id, NULL)
ON CONFLICT DO NOTHING;

-- name: SelectGraphNode :many
SELECT id
FROM virtual_entities
WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: UpsertScopeMemberships :many
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT s, @member_node_id::uuid, false FROM unnest(@scope_node_ids::uuid[]) AS s
ON CONFLICT (virtual_entity_id, member_entity_id) DO UPDATE SET capped = false
RETURNING id;

-- name: DeleteMembershipCaps :exec
DELETE FROM entity_membership_caps
WHERE membership_id = ANY(@membership_ids::uuid[]);

-- name: InsertScopeBindings :exec
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT @node_id::uuid, s, NULL FROM unnest(@scope_node_ids::uuid[]) AS s
ON CONFLICT DO NOTHING;

-- name: SelectScopedRoleIDs :many
SELECT id
FROM roles
WHERE scope_type = @scope_type AND scope_id = @scope_id;

-- name: SelectRelatedShareIDs :many
SELECT id
FROM entity_shares
WHERE (target_entity_type = @entity_type AND target_entity_id = @entity_id)
   OR (recipient_entity_type = @entity_type AND recipient_entity_id = @entity_id);

-- name: DeleteGraphNode :exec
DELETE FROM virtual_entities
WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: DeleteGraphLabels :exec
DELETE FROM entity_labels
WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: SelectRolePresets :many
SELECT id, name, role_name_template, auto_assign
FROM role_presets
WHERE scope_type = @scope_type
  AND deleted_at IS NULL
  AND (scope_id IS NULL OR scope_id = @scope_id)
ORDER BY created_at, id;

-- name: SelectRolePresetPermissions :many
SELECT entity_type, permission
FROM role_permission_presets
WHERE role_preset_id = @role_preset_id
ORDER BY entity_type, permission;

-- name: InsertPresetRole :one
INSERT INTO roles (name, source, status, auto_assign, role_preset_id, scope_type, scope_id)
VALUES (@name, 'system', 'active', @auto_assign, @role_preset_id, @scope_type, @scope_id)
RETURNING id;

-- name: InsertRolePermission :exec
INSERT INTO permissions (role_id, entity_type, permission)
VALUES (@role_id, @entity_type, @permission);
