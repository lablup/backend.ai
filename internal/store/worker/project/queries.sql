-- name: Current :many
SELECT p.id, p.state, COALESCE(p.desired_state, '')::text AS desired_state
FROM projects p
WHERE p.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the project.
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'deleted'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY p.id
LIMIT @lim;

-- name: BeginPurgeOwnedCandidates :many
-- A project that its owner requested to purge goes from ready to purging with no soft delete.
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'ready'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY p.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT (
        EXISTS (SELECT 1 FROM deployments c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM deployment_groups c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM sessions c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM vfolders c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM model_cards c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM networks c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM session_groups g JOIN replica_groups r ON r.session_group_id = g.id WHERE g.project_id = p.id)
    )
ORDER BY p.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE projects p
SET state = 'purging', updated_at = now()
WHERE p.id = ANY(@ids::uuid[]) AND p.state = 'deleted' AND p.desired_state = 'purged'
RETURNING p.id;

-- name: BeginPurgeOwned :many
UPDATE projects p
SET state = 'purging', deleted_at = now(), updated_at = now()
WHERE p.id = ANY(@ids::uuid[]) AND p.state = 'ready' AND p.desired_state = 'purged'
RETURNING p.id;

-- name: LockPurging :many
SELECT p.id
FROM projects p
WHERE p.id = ANY(@ids::uuid[]) AND p.state = 'purging' AND p.desired_state = 'purged'
ORDER BY p.id
FOR UPDATE;

-- name: WithChildren :many
SELECT p.id
FROM projects p
WHERE p.id = ANY(@ids::uuid[])
    AND (
        EXISTS (SELECT 1 FROM deployments c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM deployment_groups c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM sessions c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM vfolders c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM model_cards c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM networks c WHERE c.project_id = p.id)
        OR EXISTS (SELECT 1 FROM session_groups g JOIN replica_groups r ON r.session_group_id = g.id WHERE g.project_id = p.id)
    );

-- name: DeleteProjectSessionGroups :many
DELETE FROM session_groups
WHERE project_id = @project_id
RETURNING id;

-- name: DeleteProjectSessionTemplates :many
DELETE FROM session_templates
WHERE project_id = @project_id
RETURNING id;

-- name: DeleteProjectRecipes :many
DELETE FROM recipes
WHERE project_id = @project_id
RETURNING id;

-- name: DeleteProjectAutoMounts :many
DELETE FROM vfolder_auto_mounts
WHERE project_id = @project_id
RETURNING id;

-- name: DeleteProjectAutoGeneratedFiles :many
DELETE FROM auto_generated_files
WHERE entity_type = 'project' AND entity_id = @project_id
RETURNING id;

-- name: DeleteProject :execrows
DELETE FROM projects
WHERE id = @id;
