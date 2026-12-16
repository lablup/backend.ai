-- name: ListDomainShares :many
-- The targets of every resource group are read, so the cross join scans the targets: delete the
-- mark when the read narrows the targets by an index.
/* @sqlc-vet-disable */
SELECT g.id AS resource_group_id, d.id AS domain_id, f.id AS fair_share_id, f.weight,
       f.fair_share_factor, f.normalized_usage,
       f.lookback_start, f.lookback_end, f.last_calculated_at, f.created_at, f.updated_at
FROM resource_groups AS g
CROSS JOIN domains AS d
LEFT JOIN domain_fair_shares AS f ON f.resource_group_id = g.id AND f.domain_id = d.id
WHERE g.id = ANY(@resource_group_ids::uuid[])
  AND d.deleted_at IS NULL
  AND (cardinality(@domain_ids::uuid[]) = 0 OR d.id = ANY(@domain_ids::uuid[]));

-- name: ListProjectShares :many
-- The targets of every resource group are read, so the cross join scans the targets: delete the
-- mark when the read narrows the targets by an index.
/* @sqlc-vet-disable */
SELECT g.id AS resource_group_id, p.id AS project_id, p.domain_id, f.id AS fair_share_id, f.weight,
       f.fair_share_factor, f.normalized_usage,
       f.lookback_start, f.lookback_end, f.last_calculated_at, f.created_at, f.updated_at
FROM resource_groups AS g
CROSS JOIN projects AS p
LEFT JOIN project_fair_shares AS f ON f.resource_group_id = g.id AND f.project_id = p.id
WHERE g.id = ANY(@resource_group_ids::uuid[])
  AND p.deleted_at IS NULL
  AND (cardinality(@project_ids::uuid[]) = 0 OR p.id = ANY(@project_ids::uuid[]))
  AND (cardinality(@domain_ids::uuid[]) = 0 OR p.domain_id = ANY(@domain_ids::uuid[]));

-- name: ListUserShares :many
-- The targets of every resource group are read, so the cross join scans the targets: delete the
-- mark when the read narrows the targets by an index.
/* @sqlc-vet-disable */
SELECT g.id AS resource_group_id, m.user_id, m.project_id, f.id AS fair_share_id, f.weight,
       f.fair_share_factor, f.normalized_usage,
       f.lookback_start, f.lookback_end, f.last_calculated_at, f.scheduling_rank, f.created_at, f.updated_at
FROM resource_groups AS g
CROSS JOIN (
    SELECT DISTINCT member.entity_id AS user_id, p.id AS project_id
    FROM projects AS p
    JOIN virtual_entities AS governor ON governor.entity_type = 'project' AND governor.entity_id = p.id
    JOIN scope_bindings AS sb ON sb.scope_entity_id = governor.id
    JOIN entity_memberships AS em ON em.virtual_entity_id = sb.virtual_entity_id
    JOIN virtual_entities AS member ON member.id = em.member_entity_id AND member.entity_type = 'user'
    JOIN users AS u ON u.id = member.entity_id
    WHERE p.deleted_at IS NULL
      AND u.deleted_at IS NULL
      AND (cardinality(@project_ids::uuid[]) = 0 OR p.id = ANY(@project_ids::uuid[]))
      AND (cardinality(@user_ids::uuid[]) = 0 OR member.entity_id = ANY(@user_ids::uuid[]))
) AS m
LEFT JOIN user_fair_shares AS f ON f.resource_group_id = g.id AND f.user_id = m.user_id AND f.project_id = m.project_id
WHERE g.id = ANY(@resource_group_ids::uuid[]);

-- name: UpsertDomainShareWeight :exec
INSERT INTO domain_fair_shares (resource_group_id, domain_id, weight)
VALUES (@resource_group_id, @domain_id, sqlc.narg(weight)::numeric)
ON CONFLICT (resource_group_id, domain_id) DO UPDATE SET weight = EXCLUDED.weight, updated_at = now();

-- name: UpsertProjectShareWeight :exec
INSERT INTO project_fair_shares (resource_group_id, project_id, weight)
VALUES (@resource_group_id, @project_id, sqlc.narg(weight)::numeric)
ON CONFLICT (resource_group_id, project_id) DO UPDATE SET weight = EXCLUDED.weight, updated_at = now();

-- name: UpsertUserShareWeight :exec
INSERT INTO user_fair_shares (resource_group_id, user_id, project_id, weight)
VALUES (@resource_group_id, @user_id, @project_id, sqlc.narg(weight)::numeric)
ON CONFLICT (resource_group_id, user_id, project_id) DO UPDATE SET weight = EXCLUDED.weight, updated_at = now();

-- name: ListDomainShareSlots :many
SELECT s.fair_share_id, t.slot_name, s.decayed_usage::text AS decayed_usage
FROM domain_fair_share_slots AS s
JOIN resource_slot_types AS t ON t.id = s.resource_slot_type_id
WHERE s.fair_share_id = ANY(@fair_share_ids::uuid[]);

-- name: ListProjectShareSlots :many
SELECT s.fair_share_id, t.slot_name, s.decayed_usage::text AS decayed_usage
FROM project_fair_share_slots AS s
JOIN resource_slot_types AS t ON t.id = s.resource_slot_type_id
WHERE s.fair_share_id = ANY(@fair_share_ids::uuid[]);

-- name: ListUserShareSlots :many
SELECT s.fair_share_id, t.slot_name, s.decayed_usage::text AS decayed_usage
FROM user_fair_share_slots AS s
JOIN resource_slot_types AS t ON t.id = s.resource_slot_type_id
WHERE s.fair_share_id = ANY(@fair_share_ids::uuid[]);

-- name: ListShareDefaultWeights :many
SELECT g.id AS resource_group_id, p.fair_share_default_weight::text AS default_weight
FROM resource_groups AS g
JOIN scheduling_profiles AS p ON p.id = g.scheduling_profile_id
WHERE g.id = ANY(@resource_group_ids::uuid[]);

-- name: ListProjectDomains :many
SELECT id, domain_id
FROM projects
WHERE id = ANY(@project_ids::uuid[]);

-- name: ListProjectsOfDomains :many
SELECT id
FROM projects
WHERE domain_id = ANY(@domain_ids::uuid[]);
