-- name: GetNetwork :one
SELECT n.id, n.name, n.driver, n.allowed_scope, n.project_id, (SELECT p.domain_id FROM projects p WHERE p.id = n.project_id) AS domain_id,
    n.state, COALESCE(n.desired_state, '')::text AS desired_state, n.created_at, n.updated_at
FROM networks n
WHERE n.id = @id;

-- name: LockNetwork :one
SELECT n.id, n.name, n.driver, n.allowed_scope, n.project_id, (SELECT p.domain_id FROM projects p WHERE p.id = n.project_id) AS domain_id,
    n.state, COALESCE(n.desired_state, '')::text AS desired_state, n.created_at, n.updated_at
FROM networks n
WHERE n.id = @id
FOR UPDATE OF n;

-- name: CreateNetwork :one
INSERT INTO networks AS n (name, driver, allowed_scope, project_id, state, state_changed_at)
VALUES (@name, @driver, @allowed_scope, @project_id, 'creating', now())
RETURNING n.id, n.name, n.driver, n.allowed_scope, n.project_id, (SELECT p.domain_id FROM projects p WHERE p.id = n.project_id) AS domain_id,
    n.state, COALESCE(n.desired_state, '')::text AS desired_state, n.created_at, n.updated_at;

-- name: UpdateNetwork :one
UPDATE networks AS n
SET name = COALESCE(sqlc.narg(name)::varchar, n.name),
    allowed_scope = COALESCE(sqlc.narg(allowed_scope)::varchar, n.allowed_scope),
    updated_at = now()
WHERE n.id = @id AND n.desired_state IS NULL AND n.owner_session_id IS NULL
RETURNING n.id, n.name, n.driver, n.allowed_scope, n.project_id, (SELECT p.domain_id FROM projects p WHERE p.id = n.project_id) AS domain_id,
    n.state, COALESCE(n.desired_state, '')::text AS desired_state, n.created_at, n.updated_at;

-- name: RequestPurgeNetwork :one
UPDATE networks AS n
SET desired_state = 'purged', updated_at = now()
WHERE n.id = @id AND n.desired_state IS NULL
RETURNING n.id, n.name, n.driver, n.allowed_scope, n.project_id, (SELECT p.domain_id FROM projects p WHERE p.id = n.project_id) AS domain_id,
    n.state, COALESCE(n.desired_state, '')::text AS desired_state, n.created_at, n.updated_at;

-- name: LockProjectForNetwork :one
-- The project row is held until the end of the transaction, so the creates of one project count one after the other.
SELECT p.id, p.state, p.domain_id,
    (SELECT rp.max_network_count FROM resource_policies rp WHERE rp.id = p.resource_policy_id) AS max_network_count
FROM projects p
WHERE p.id = @id
FOR NO KEY UPDATE OF p;

-- name: CountNetworksOfProject :one
-- The networks a session owns are not counted.
SELECT count(*)::int AS total
FROM networks n
WHERE n.project_id = @project_id AND n.owner_session_id IS NULL;

-- name: IsOwnedNetwork :one
SELECT EXISTS (SELECT 1 FROM networks WHERE id = @id AND owner_session_id IS NOT NULL) AS owned;

-- name: ProjectsOfDomains :many
SELECT id FROM projects WHERE domain_id = ANY(@domain_ids::uuid[]);

-- name: DomainsOfProjects :many
SELECT id, domain_id FROM projects WHERE id = ANY(@project_ids::uuid[]);

-- name: NetworkDriverOfProject :one
-- The default network driver a network is created with: the named resource group, or else the
-- first active resource group that has a driver and is related to the project and its domain (the
-- default one first, then by name).
SELECT rg.network_driver
FROM resource_groups rg
JOIN project_resource_group_relations pr ON pr.resource_group_id = rg.id AND pr.project_id = @project_id
JOIN projects p ON p.id = pr.project_id
JOIN domain_resource_group_relations dr ON dr.resource_group_id = rg.id AND dr.domain_id = p.domain_id
WHERE rg.is_active AND rg.network_driver IS NOT NULL
    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR rg.id = sqlc.narg(resource_group_id)::uuid)
ORDER BY rg.is_default DESC, rg.name
LIMIT 1;
