-- name: InsertGraphNode :one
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

-- name: SelectGraphNode :one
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
  AND state = 'ready'
  AND (scope_id IS NULL OR scope_id = @scope_id)
ORDER BY created_at, id;

-- name: SelectRolePreset :one
SELECT id, name, role_name_template, auto_assign
FROM role_presets
WHERE id = @id AND state = 'ready';

-- name: SelectPresetRoleExists :one
SELECT EXISTS (
    SELECT 1 FROM roles
    WHERE role_preset_id = @role_preset_id AND scope_type = @scope_type AND scope_id = @scope_id
);

-- name: InsertPresetRole :one
INSERT INTO roles (name, source, state, auto_assign, role_preset_id, scope_type, scope_id)
VALUES (@name, 'system', 'ready', @auto_assign, @role_preset_id, @scope_type, @scope_id)
RETURNING id;

-- name: InsertPresetRolePermissions :exec
INSERT INTO permissions (role_id, entity_type, permission)
SELECT @role_id::uuid, entity_type, permission
FROM role_permission_presets
WHERE role_preset_id = @role_preset_id
ORDER BY entity_type, permission;

-- name: DeleteGraphOwn :exec
DELETE FROM entity_memberships
WHERE virtual_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @scope_type AND v.entity_id = @scope_id)
  AND member_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @entity_type AND v.entity_id = @entity_id);

-- name: DeleteGraphGovern :exec
DELETE FROM scope_bindings
WHERE virtual_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @entity_type AND v.entity_id = @entity_id)
  AND scope_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @scope_type AND v.entity_id = @scope_id);

-- name: InsertGraphGovern :exec
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
VALUES (@entity_node_id, @scope_node_id, @permission_cap::smallint)
ON CONFLICT DO NOTHING;

-- name: UpsertGraphShare :one
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
VALUES (@scope_node_id, @entity_node_id, true)
ON CONFLICT (virtual_entity_id, member_entity_id) DO UPDATE SET capped = entity_memberships.capped
RETURNING id, capped;

-- name: UpsertShareCaps :exec
INSERT INTO entity_membership_caps (membership_id, permission, all_fields)
SELECT @membership_id::uuid, b, true FROM unnest(@bits::smallint[]) AS b
ON CONFLICT (membership_id, permission) DO UPDATE SET all_fields = true;

-- name: DeleteShareCapFields :exec
DELETE FROM entity_membership_fields
WHERE cap_id IN (
    SELECT id FROM entity_membership_caps
    WHERE membership_id = @membership_id AND permission = ANY(@bits::smallint[]));

-- name: DeleteShareCaps :exec
DELETE FROM entity_membership_caps
WHERE membership_id IN (
        SELECT m.id FROM entity_memberships m
        WHERE m.virtual_entity_id = (
                SELECT v.id FROM virtual_entities v WHERE v.entity_type = @scope_type AND v.entity_id = @scope_id)
          AND m.member_entity_id = (
                SELECT v.id FROM virtual_entities v WHERE v.entity_type = @entity_type AND v.entity_id = @entity_id)
          AND m.capped)
  AND permission = ANY(@bits::smallint[]);

-- name: DeleteGraphShare :exec
DELETE FROM entity_memberships
WHERE virtual_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @scope_type AND v.entity_id = @scope_id)
  AND member_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @entity_type AND v.entity_id = @entity_id)
  AND capped;

-- name: DeleteEmptyGraphShare :exec
DELETE FROM entity_memberships
WHERE virtual_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @scope_type AND v.entity_id = @scope_id)
  AND member_entity_id = (
        SELECT v.id FROM virtual_entities v WHERE v.entity_type = @entity_type AND v.entity_id = @entity_id)
  AND capped
  AND NOT EXISTS (SELECT 1 FROM entity_membership_caps c WHERE c.membership_id = entity_memberships.id);

-- name: DeleteGraphMembership :exec
DELETE FROM entity_memberships
WHERE virtual_entity_id = @scope_node_id AND member_entity_id = @entity_node_id;

-- name: InsertGraphShare :one
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
VALUES (@scope_node_id, @entity_node_id, true)
RETURNING id;

-- name: SelectReachedMembers :many
SELECT DISTINCT member.entity_id::uuid AS entity_id
FROM entity_memberships AS em
JOIN virtual_entities AS member ON member.id = em.member_entity_id
JOIN scope_bindings AS sb ON sb.virtual_entity_id = em.virtual_entity_id
JOIN virtual_entities AS governor ON governor.id = sb.scope_entity_id
WHERE governor.entity_type = @scope_type AND governor.entity_id = @scope_id
  AND member.entity_type = @member_type AND member.entity_id = ANY(@member_ids::uuid[]);

-- name: MoveGraphShareMemberships :exec
UPDATE entity_memberships SET virtual_entity_id = @to_node_id::uuid
WHERE virtual_entity_id = @from_node_id::uuid AND member_entity_id IN (
    SELECT id FROM virtual_entities WHERE entity_type = @share_type);

-- name: MoveGraphShareBindings :exec
UPDATE scope_bindings SET scope_entity_id = @to_node_id::uuid
WHERE scope_entity_id = @from_node_id::uuid AND virtual_entity_id IN (
    SELECT id FROM virtual_entities WHERE entity_type = @share_type);

-- name: DeleteGraphLends :exec
DELETE FROM entity_memberships WHERE member_entity_id = @node_id::uuid AND capped;

-- name: MirrorGraphMemberships :exec
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped, source_auth_provider_id)
SELECT m.virtual_entity_id, @to_node_id::uuid, m.capped, m.source_auth_provider_id
FROM entity_memberships m
WHERE m.member_entity_id = @from_node_id::uuid AND m.virtual_entity_id <> @from_node_id::uuid
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

-- name: MirrorGraphCaps :exec
INSERT INTO entity_membership_caps (membership_id, permission, all_fields)
SELECT t.id, c.permission, c.all_fields
FROM entity_memberships s
JOIN entity_memberships t ON t.virtual_entity_id = s.virtual_entity_id AND t.member_entity_id = @to_node_id::uuid
JOIN entity_membership_caps c ON c.membership_id = s.id
WHERE s.member_entity_id = @from_node_id::uuid AND s.virtual_entity_id <> @from_node_id::uuid
ON CONFLICT (membership_id, permission) DO NOTHING;

-- name: MirrorGraphCapFields :exec
INSERT INTO entity_membership_fields (cap_id, path)
SELECT tc.id, f.path
FROM entity_memberships s
JOIN entity_memberships t ON t.virtual_entity_id = s.virtual_entity_id AND t.member_entity_id = @to_node_id::uuid
JOIN entity_membership_caps c ON c.membership_id = s.id
JOIN entity_membership_caps tc ON tc.membership_id = t.id AND tc.permission = c.permission
JOIN entity_membership_fields f ON f.cap_id = c.id
WHERE s.member_entity_id = @from_node_id::uuid AND s.virtual_entity_id <> @from_node_id::uuid
ON CONFLICT (cap_id, path) DO NOTHING;

-- name: MirrorGraphBindings :exec
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT @to_node_id::uuid, b.scope_entity_id, b.permission_cap
FROM scope_bindings b
WHERE b.virtual_entity_id = @from_node_id::uuid AND b.scope_entity_id <> @from_node_id::uuid
ON CONFLICT (virtual_entity_id, scope_entity_id) DO NOTHING;
