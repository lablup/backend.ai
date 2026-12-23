-- name: CurrentGroups :many
SELECT id, state, desired_state
FROM deployment_groups
WHERE id = ANY(@ids::uuid[]);

-- name: GroupFacts :many
-- The components of the groups in state that have work: a ready group only while a component
-- waits, was not ready yet or is removed, or its termination is requested. ids NULL means all.
-- backed_off is for the failures of create_components.
SELECT g.id AS group_id, g.state AS group_state, g.desired_state,
    EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'deployment_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'create_components')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    ) AS backed_off,
    c.id AS component_id, c.name, c.state, c.deployment_id,
    ARRAY(SELECT e.depends_on_component_id FROM deployment_group_dependencies e WHERE e.component_id = c.id)::uuid[] AS depends_on,
    (c.ready_at IS NOT NULL)::boolean AS was_ready,
    -- The wait starts when the last component depended on was made and the component was
    -- added, whichever is later; when it depends on none, when it was added.
    COALESCE((
        CASE WHEN NOT EXISTS (SELECT 1 FROM deployment_group_dependencies e WHERE e.component_id = c.id) THEN c.created_at
        ELSE (
            SELECT CASE WHEN bool_and(t.state IN ('created', 'failed')) THEN GREATEST(c.created_at, max(t.state_changed_at)) END
            FROM deployment_group_dependencies e
            JOIN deployment_group_components t ON t.id = e.depends_on_component_id
            WHERE e.component_id = c.id
        ) END
    ) + g.dependency_timeout_seconds * interval '1 second' <= now(), false)::boolean AS overdue,
    (d.id IS NOT NULL AND d.state <> 'terminated')::boolean AS live,
    COALESCE(d.desired_state = 'terminated', false)::boolean AS ending,
    -- Ready: the deployment is ready, a running replica of its current revision takes traffic
    -- and passes the health check the revision has, and it has a URL when a component
    -- depends on it.
    (c.state = 'created' AND COALESCE(d.state = 'ready', false)
        AND (COALESCE(d.url, '') <> '' OR NOT EXISTS (SELECT 1 FROM deployment_group_dependencies e WHERE e.depends_on_component_id = c.id))
        AND EXISTS (
            SELECT 1
            FROM replica_groups pg
            JOIN replicas r ON r.replica_group_id = pg.id AND r.revision_id = pg.current_revision_id
            JOIN deployment_revisions v ON v.id = pg.current_revision_id
            WHERE pg.id = d.primary_replica_group_id AND r.state = 'running' AND r.traffic = 'active'
                AND (v.health_check_port IS NULL OR EXISTS (
                    SELECT 1 FROM runtime_objects o
                    WHERE o.external_kind = @health_kind::text AND o.external_id = r.id::text AND o.observed_state = @healthy::text
                ))
        ))::boolean AS ready
FROM deployment_groups g
JOIN deployment_group_components c ON c.deployment_group_id = g.id
LEFT JOIN deployments d ON d.id = c.deployment_id
WHERE g.state <> 'terminated' AND g.state = ANY(@states::text[])
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (g.desired_state = 'terminated' OR g.state NOT IN ('ready', 'failed')
        OR EXISTS (
            SELECT 1 FROM deployment_group_components w
            WHERE w.deployment_group_id = g.id
                AND (w.state = 'terminating' OR (g.state = 'ready' AND w.state IN ('waiting', 'created') AND w.ready_at IS NULL))
        ))
ORDER BY g.id, c.id;

-- name: GroupsWithoutComponents :many
-- A group whose components were all removed has no row in GroupFacts.
SELECT g.id, g.state, g.desired_state
FROM deployment_groups g
WHERE g.state <> 'terminated' AND g.state = ANY(@states::text[])
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM deployment_group_components c WHERE c.deployment_group_id = g.id);

-- name: LockGroups :many
SELECT id
FROM deployment_groups
WHERE id = ANY(@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: MoveGroups :exec
UPDATE deployment_groups
SET state = @to_state::text, state_changed_at = now(), updated_at = now(),
    terminated_at = CASE WHEN @to_state::text = 'terminated' THEN now() END
WHERE id = ANY(@ids::uuid[]);

-- name: SetComponentState :exec
UPDATE deployment_group_components
SET state = @state::text, state_changed_at = now()
WHERE id = ANY(@ids::uuid[]) AND state <> @state::text;

-- name: MarkComponentsReady :exec
UPDATE deployment_group_components
SET ready_at = now()
WHERE id = ANY(@ids::uuid[]) AND ready_at IS NULL;

-- name: ComponentSpec :one
SELECT spec FROM deployment_group_components WHERE id = @id;

-- name: ComponentDependencies :many
SELECT e.id, t.deployment_id
FROM deployment_group_dependencies e
JOIN deployment_group_components t ON t.id = e.depends_on_component_id
WHERE e.component_id = @component_id AND e.token IS NULL
ORDER BY e.id;

-- name: InsertGroupAccessToken :exec
INSERT INTO deployment_access_tokens (id, deployment_id, token_hash, deployment_group_id)
VALUES (@id, @deployment_id, @token_hash, @deployment_group_id);

-- name: SetDependencyToken :exec
UPDATE deployment_group_dependencies
SET access_token_id = @access_token_id, token = @token
WHERE id = @id;

-- name: DeleteComponentTokens :exec
-- The tokens issued to the component and the ones the group issued for it.
DELETE FROM deployment_access_tokens
WHERE id IN (
        SELECT e.access_token_id FROM deployment_group_dependencies e
        WHERE (e.component_id = @component_id OR e.depends_on_component_id = @component_id) AND e.access_token_id IS NOT NULL
    )
    OR (deployment_id = @deployment_id AND deployment_group_id = @deployment_group_id);

-- name: DeleteComponent :exec
DELETE FROM deployment_group_components WHERE id = @id;
