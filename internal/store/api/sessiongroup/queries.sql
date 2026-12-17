-- name: CreateSessionGroup :one
INSERT INTO session_groups AS g (project_id, owner_user_id, placement_direction, placement_enforcement)
VALUES (@project_id, @owner_user_id, @placement_direction, @placement_enforcement)
RETURNING g.id, g.project_id, g.owner_user_id, g.placement_direction, g.placement_enforcement, g.created_at, g.updated_at, g.deleted_at,
    (SELECT p.domain_id FROM projects p WHERE p.id = g.project_id) AS domain_id;

-- name: GetSessionGroup :one
SELECT g.id, g.project_id, g.owner_user_id, g.placement_direction, g.placement_enforcement, g.created_at, g.updated_at, g.deleted_at,
    (SELECT p.domain_id FROM projects p WHERE p.id = g.project_id) AS domain_id,
    EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id) AS owned_by_replica_group
FROM session_groups g
WHERE g.id = @id;

-- name: LockSessionGroup :one
SELECT g.id, g.project_id, g.owner_user_id, g.placement_direction, g.placement_enforcement, g.created_at, g.updated_at, g.deleted_at,
    (SELECT p.domain_id FROM projects p WHERE p.id = g.project_id) AS domain_id,
    EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id) AS owned_by_replica_group
FROM session_groups g
WHERE g.id = @id
FOR UPDATE OF g;

-- name: UpdateSessionGroup :one
UPDATE session_groups AS g
SET placement_direction = COALESCE(sqlc.narg(placement_direction)::varchar, g.placement_direction),
    placement_enforcement = COALESCE(sqlc.narg(placement_enforcement)::varchar, g.placement_enforcement),
    updated_at = now()
WHERE g.id = @id
RETURNING g.id, g.project_id, g.owner_user_id, g.placement_direction, g.placement_enforcement, g.created_at, g.updated_at, g.deleted_at,
    (SELECT p.domain_id FROM projects p WHERE p.id = g.project_id) AS domain_id,
    EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id) AS owned_by_replica_group;

-- name: DeleteSessionGroup :execrows
DELETE FROM session_groups WHERE id = @id;

-- name: SessionGroupOwned :one
SELECT EXISTS (SELECT 1 FROM replica_groups WHERE session_group_id = @id) AS owned;

-- name: ProjectsOfDomains :many
SELECT id FROM projects WHERE domain_id = ANY(@domain_ids::uuid[]);

-- name: DomainsOfProjects :many
SELECT id, domain_id FROM projects WHERE id = ANY(@project_ids::uuid[]);

-- name: SessionIDsOfScopes :many
SELECT s.id
FROM sessions s
JOIN session_groups g ON g.id = s.session_group_id
WHERE g.project_id = ANY(@project_ids::uuid[]) OR g.owner_user_id = ANY(@user_ids::uuid[]);
