-- name: CurrentGroups :many
SELECT id, state, desired_state
FROM deployment_groups
WHERE id = ANY(@ids::uuid[]);

-- name: DependedDeployments :many
-- The deployments of the components another one depends on, of the groups in state, not in skip,
-- ids NULL meaning any, whose readiness is read: a creating group, and a ready one with a
-- component that waits or was not ready yet.
SELECT t.deployment_id
FROM deployment_groups g
JOIN deployment_group_components t ON t.deployment_group_id = g.id
WHERE g.state = @state::text AND g.desired_state = 'ready'
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT g.id = ANY(@skip::uuid[])
    AND (g.state = 'creating' OR (g.state = 'ready' AND EXISTS (
        SELECT 1 FROM deployment_group_components w
        WHERE w.deployment_group_id = g.id AND w.state IN ('waiting', 'created') AND w.ready_at IS NULL)))
    AND EXISTS (SELECT 1 FROM deployment_group_dependencies e WHERE e.depends_on_component_id = t.id);

-- name: GroupFacts :many
-- At most lim groups in state, not in skip, with their components, ids NULL meaning any.
-- backed_off is for the failures of phase. With due set, only the groups on which that phase
-- has work, as deployment.GroupFact.Due decides again from the rows. addressed are the
-- deployments of DependedDeployments that have a public URL.
SELECT g.id, g.state, g.desired_state, g.backed_off, g.components::jsonb AS components
FROM (
    SELECT g.id, g.state, g.desired_state,
        EXISTS (
            SELECT 1
            FROM (
                SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
                FROM transition_history h
                WHERE h.target_id = g.id AND h.target_type = 'deployment_group' AND h.category = 'state'
                    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
                ORDER BY h.created_at DESC, h.id DESC
                LIMIT 1
            ) l
            WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
                AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
        ) AS backed_off,
        (
            SELECT COALESCE(jsonb_agg(jsonb_build_object(
                'id', c.id, 'name', c.name, 'state', c.state, 'deployment_id', c.deployment_id,
                'depends_on', (SELECT COALESCE(jsonb_agg(e.depends_on_component_id), '[]'::jsonb)
                    FROM deployment_group_dependencies e WHERE e.component_id = c.id),
                'was_ready', c.ready_at IS NOT NULL,
                -- The wait starts when the last component depended on was made and the component
                -- was added, whichever is later; when it depends on none, when it was added.
                'overdue', COALESCE((
                    CASE WHEN NOT EXISTS (SELECT 1 FROM deployment_group_dependencies e WHERE e.component_id = c.id) THEN c.created_at
                    ELSE (
                        SELECT CASE WHEN bool_and(t.state IN ('created', 'failed')) THEN GREATEST(c.created_at, max(t.state_changed_at)) END
                        FROM deployment_group_dependencies e
                        JOIN deployment_group_components t ON t.id = e.depends_on_component_id
                        WHERE e.component_id = c.id
                    ) END
                ) + g.dependency_timeout_seconds * interval '1 second' <= now(), false),
                'live', d.id IS NOT NULL AND d.state <> 'terminated',
                'ending', COALESCE(d.desired_state = 'terminated', false),
                -- Ready: the deployment is ready, a running replica of its current revision
                -- takes traffic and passes the health check the revision has, and it has a public
                -- URL when a component depends on it.
                'ready', c.state = 'created' AND COALESCE(d.state = 'ready', false)
                    AND (d.id = ANY(@addressed::uuid[]) OR NOT EXISTS (SELECT 1 FROM deployment_group_dependencies e WHERE e.depends_on_component_id = c.id))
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
                    )
            ) ORDER BY c.id), '[]'::jsonb)
            FROM deployment_group_components c
            LEFT JOIN deployments d ON d.id = c.deployment_id
            WHERE c.deployment_group_id = g.id
        ) AS components
    FROM deployment_groups g
    WHERE g.state <> 'terminated' AND g.state = @state::text
        AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
        AND NOT g.id = ANY(@skip::uuid[])
        -- A ready or failed group has work only while a component waits, was not ready yet or is
        -- removed, or its termination is requested; the others are not read further.
        AND (g.desired_state = 'terminated' OR g.state NOT IN ('ready', 'failed')
            OR EXISTS (
                SELECT 1 FROM deployment_group_components w
                WHERE w.deployment_group_id = g.id
                    AND (w.state = 'terminating' OR (g.state = 'ready' AND w.state IN ('waiting', 'created') AND w.ready_at IS NULL))
            ))
    -- The components of a group are read once, not for each use of them below.
    OFFSET 0
) g
WHERE CASE
    WHEN @due::text = '' THEN true
    WHEN g.backed_off THEN false
    WHEN @due::text = 'begin_terminating' THEN g.desired_state = 'terminated'
    WHEN @due::text = 'finish_terminating' THEN NOT EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(state text, live boolean)
        WHERE w.live OR w.state = 'terminating')
    WHEN @due::text = 'end_components' THEN EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(id uuid, state text, live boolean, ending boolean)
        WHERE (w.state = 'terminating' AND NOT (w.live AND w.ending))
            OR (w.state <> 'terminating' AND g.state = 'terminating' AND w.live AND NOT w.ending
                AND NOT EXISTS (
                    SELECT 1 FROM jsonb_to_recordset(g.components) AS t(live boolean, depends_on jsonb)
                    WHERE t.live AND t.depends_on @> to_jsonb(w.id))))
    WHEN g.desired_state <> 'ready' THEN false
    WHEN @due::text = 'finish_creating' THEN NOT EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(state text, ready boolean, was_ready boolean)
        WHERE w.state NOT IN ('terminating', 'terminated') AND NOT w.ready AND NOT (w.state = 'created' AND w.was_ready))
    WHEN @due::text = 'create_components' THEN EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(state text, depends_on jsonb)
        WHERE w.state = 'waiting' AND NOT EXISTS (
            SELECT 1 FROM jsonb_to_recordset(g.components) AS t(id uuid, state text, ready boolean)
            WHERE w.depends_on @> to_jsonb(t.id) AND NOT (t.state = 'created' AND t.ready)))
    WHEN @due::text = 'mark_ready' THEN EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(ready boolean, was_ready boolean)
        WHERE w.ready AND NOT w.was_ready)
    -- fail_creating and fail_components
    ELSE EXISTS (
        SELECT 1 FROM jsonb_to_recordset(g.components) AS w(state text, ready boolean, was_ready boolean, overdue boolean)
        WHERE w.state IN ('waiting', 'created') AND NOT w.ready AND NOT w.was_ready AND w.overdue)
END
ORDER BY g.id
LIMIT @lim;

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

-- name: LockTokenTargets :exec
-- The deployments depended on, which a termination updates: the share lock makes the termination
-- wait for the issue to commit, and the issue wait for the termination and read what it wrote.
SELECT id
FROM deployments
WHERE id = ANY(@ids::uuid[])
ORDER BY id
FOR SHARE;

-- name: LockTokenIngresses :many
-- The ingresses of ids that take a token: one whose deletion is wanted is left out.
SELECT id
FROM ingresses
WHERE id = ANY(@ids::uuid[]) AND desired_state IS DISTINCT FROM 'purged'
ORDER BY id
FOR SHARE;

-- name: InsertGroupAccessToken :exec
-- A token without an expiry, which the dependency has to refer to at the commit.
INSERT INTO ingress_access_tokens (id, ingress_id, token_hash)
VALUES (@id, @ingress_id, @token_hash);

-- name: SetDependencyToken :exec
UPDATE deployment_group_dependencies
SET access_token_id = @access_token_id, token = @token
WHERE id = @id;

-- name: DeleteDependencyTokens :exec
-- The tokens of the dependencies of the components and of the ones on them.
DELETE FROM ingress_access_tokens
WHERE id = ANY(ARRAY(
    SELECT e.access_token_id FROM deployment_group_dependencies e
    WHERE (e.component_id = ANY(@component_ids::uuid[]) OR e.depends_on_component_id = ANY(@component_ids::uuid[]))
        AND e.access_token_id IS NOT NULL
));

-- name: DeleteComponents :exec
DELETE FROM deployment_group_components WHERE id = ANY(@ids::uuid[]);

-- name: FailedPhases :many
-- The groups of ids whose last row of the phase in the state is a failure.
SELECT w.id::uuid AS id
FROM unnest(@ids::uuid[]) AS w(id)
WHERE (
    SELECT h.result = 'failure' AND h.from_state = @state::text AND h.to_state = @state::text
    FROM transition_history h
    WHERE h.target_id = w.id AND h.target_type = 'deployment_group' AND h.category = 'state'
        AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
);
