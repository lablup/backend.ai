-- name: SelectActiveProjectRole :one
SELECT EXISTS (
    SELECT 1 FROM roles
    WHERE id = @role_id AND scope_type = 'project' AND scope_id = @project_id AND state = 'ready'
)::boolean AS active;

-- name: GrantRole :exec
INSERT INTO role_user_relations (user_id, role_id)
SELECT u, @role_id::uuid FROM unnest(@user_ids::uuid[]) AS u
ORDER BY u
ON CONFLICT (user_id, role_id) DO NOTHING;

-- name: GrantAutoAssignRoles :exec
-- The auto_assign roles of the scope, and with owner the roles of the presets that auto_assign_to_owner.
INSERT INTO role_user_relations (user_id, role_id)
SELECT u, r.id
FROM unnest(@user_ids::uuid[]) AS u
CROSS JOIN roles AS r
LEFT JOIN role_presets AS p ON p.id = r.role_preset_id
WHERE r.scope_type = @scope_type AND r.scope_id = @scope_id AND r.state = 'ready'
    AND (r.auto_assign OR (@owner::boolean AND COALESCE(p.auto_assign_to_owner, false)))
ORDER BY u, r.id
ON CONFLICT (user_id, role_id) DO NOTHING;

-- name: RevokeScopeRoles :exec
DELETE FROM role_user_relations
WHERE user_id = ANY(@user_ids::uuid[])
  AND role_id IN (SELECT id FROM roles WHERE scope_type = @scope_type AND scope_id = @scope_id);
