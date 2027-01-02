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

-- name: RequestChildrenCandidates :many
-- The conditions on the children are those of the writes below: a project one of them would
-- not change is not returned.
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'purging'
    AND (
        EXISTS (SELECT 1 FROM deployment_groups g WHERE g.project_id = p.id AND g.state <> 'terminated' AND g.desired_state <> 'terminated')
        OR EXISTS (
            SELECT 1 FROM deployments d
            WHERE d.project_id = p.id AND d.state <> 'terminated' AND d.desired_state <> 'terminated'
                AND NOT EXISTS (
                    SELECT 1 FROM deployment_group_components c
                    JOIN deployment_groups g ON g.id = c.deployment_group_id
                    WHERE c.deployment_id = d.id AND g.project_id = d.project_id AND g.state <> 'terminated'
                )
        )
        OR EXISTS (
            SELECT 1 FROM sessions s
            WHERE s.project_id = p.id AND s.state NOT IN ('terminated', 'cancelled') AND s.desired_state <> 'terminated'
                AND NOT EXISTS (
                    SELECT 1 FROM replicas r
                    JOIN deployments d ON d.id = r.deployment_id
                    WHERE r.id = s.replica_id AND d.state <> 'terminated'
                )
        )
        OR EXISTS (SELECT 1 FROM networks n WHERE n.project_id = p.id AND n.desired_state IS NULL)
        OR EXISTS (SELECT 1 FROM model_cards m WHERE m.project_id = p.id)
        OR EXISTS (
            SELECT 1 FROM vfolders v
            WHERE v.project_id = p.id AND v.state IN ('ready', 'failed', 'deleted') AND v.desired_state IS NULL
                AND NOT EXISTS (SELECT 1 FROM model_cards m WHERE m.vfolder_id = v.id)
        )
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'request_children')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY p.id
LIMIT @lim;

-- name: LockChildGroups :many
-- In the order of the ids, as the deployment group store locks them.
SELECT g.id
FROM deployment_groups g
WHERE g.project_id = @project_id AND g.state <> 'terminated' AND g.desired_state <> 'terminated'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY g.id
FOR NO KEY UPDATE OF g;

-- name: RequestGroupsTermination :exec
UPDATE deployment_groups g
SET desired_state = 'terminated', updated_at = now()
WHERE g.id = ANY(@ids::uuid[]) AND g.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: ChildDeployments :many
-- The components of an unfinished group are left to the group, which ends them in the reverse
-- order of their dependencies.
SELECT d.id
FROM deployments d
WHERE d.project_id = @project_id AND d.state <> 'terminated' AND d.desired_state <> 'terminated'
    AND NOT EXISTS (
        SELECT 1 FROM deployment_group_components c
        JOIN deployment_groups g ON g.id = c.deployment_group_id
        WHERE c.deployment_id = d.id AND g.project_id = d.project_id AND g.state <> 'terminated'
    )
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY d.id;

-- name: LockChildDeployment :many
-- The condition of ChildDeployments, read again under the lock of the row.
SELECT d.id
FROM deployments d
WHERE d.id = @id AND d.project_id = @project_id AND d.state <> 'terminated' AND d.desired_state <> 'terminated'
    AND NOT EXISTS (
        SELECT 1 FROM deployment_group_components c
        JOIN deployment_groups g ON g.id = c.deployment_group_id
        WHERE c.deployment_id = d.id AND g.project_id = d.project_id AND g.state <> 'terminated'
    )
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
FOR UPDATE OF d;

-- name: LockChildSessions :many
-- The session of a replica of an unfinished deployment is left to the deployment.
SELECT s.id
FROM sessions s
WHERE s.project_id = @project_id AND s.state NOT IN ('terminated', 'cancelled') AND s.desired_state <> 'terminated'
    AND NOT EXISTS (
        SELECT 1 FROM replicas r
        JOIN deployments d ON d.id = r.deployment_id
        WHERE r.id = s.replica_id AND d.state <> 'terminated'
    )
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY s.id
FOR UPDATE OF s;

-- name: LockChildNetworks :many
-- In the order of the ids, as the network store locks them.
SELECT n.id
FROM networks n
WHERE n.project_id = @project_id AND n.desired_state IS NULL
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = n.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY n.id
FOR NO KEY UPDATE OF n;

-- name: RequestNetworksPurge :exec
UPDATE networks n
SET desired_state = 'purged', updated_at = now()
WHERE n.id = ANY(@ids::uuid[]) AND n.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = n.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteProjectModelCards :many
DELETE FROM model_cards m
WHERE m.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = m.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
RETURNING m.id;

-- name: LockChildVFolders :many
-- A creating vfolder takes no request, and one a model card names is not purged. In the order of
-- the ids, as the vfolder store locks them.
SELECT v.id
FROM vfolders v
WHERE v.project_id = @project_id AND v.state IN ('ready', 'failed', 'deleted') AND v.desired_state IS NULL
    AND NOT EXISTS (SELECT 1 FROM model_cards m WHERE m.vfolder_id = v.id)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = v.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY v.id
FOR NO KEY UPDATE OF v;

-- name: RequestVFoldersPurge :exec
UPDATE vfolders v
SET desired_state = 'purged', updated_at = now()
WHERE v.id = ANY(@ids::uuid[]) AND v.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = v.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteDeploymentsCandidates :many
-- The conditions of LockEndedDeployments, UnreleasedDeployments and LockEndedDeploymentGroups: a
-- project that only waits is not returned.
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'purging'
    AND (
        EXISTS (
            SELECT 1 FROM deployments d
            WHERE d.project_id = p.id AND d.state = 'terminated'
                AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id)
                AND NOT EXISTS (
                    SELECT 1 FROM replica_groups r
                    WHERE r.deployment_id = d.id AND (NOT EXISTS (
                        SELECT 1 FROM runtime_objects o
                        WHERE o.external_kind = 'app_service' AND o.external_id = r.id::text AND o.observed_state = 'deleted'
                    ) OR EXISTS (
                        SELECT 1 FROM runtime_objects m
                        WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = r.id::text
                    ))
                )
                AND NOT EXISTS (
                    SELECT 1 FROM deployment_group_components c
                    JOIN deployment_groups g ON g.id = c.deployment_group_id
                    WHERE c.deployment_id = d.id AND g.state <> 'terminated'
                )
                AND NOT EXISTS (
                    SELECT 1
                    FROM replicas r
                    JOIN resource_groups g ON g.id = d.resource_group_id
                    JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
                    WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL AND r.started_at IS NOT NULL AND r.terminated_at IS NOT NULL
                        AND r.terminated_at > COALESCE(r.last_observed_at, r.started_at)
                        AND r.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
                )
        )
        OR EXISTS (
            SELECT 1 FROM deployments d
            WHERE d.project_id = p.id AND d.state = 'terminated'
                AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id AND i.desired_state IS NULL)
        )
        OR EXISTS (SELECT 1 FROM deployment_groups g WHERE g.project_id = p.id AND g.state = 'terminated')
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'delete_deployments')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY p.id
LIMIT @lim;

-- name: LockEndedDeployments :many
-- The deployments to delete, in the order of the ids. The row lock holds off a new ingress.
SELECT d.id
FROM deployments d
WHERE d.project_id = @project_id AND d.state = 'terminated'
    AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id)
    AND NOT EXISTS (
        SELECT 1 FROM replica_groups r
        WHERE r.deployment_id = d.id AND (NOT EXISTS (
            SELECT 1 FROM runtime_objects o
            WHERE o.external_kind = 'app_service' AND o.external_id = r.id::text AND o.observed_state = 'deleted'
        ) OR EXISTS (
            SELECT 1 FROM runtime_objects m
            WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = r.id::text
        ))
    )
    AND NOT EXISTS (
        SELECT 1 FROM deployment_group_components c
        JOIN deployment_groups g ON g.id = c.deployment_group_id
        WHERE c.deployment_id = d.id AND g.state <> 'terminated'
    )
    AND NOT EXISTS (
        SELECT 1
        FROM replicas r
        JOIN resource_groups g ON g.id = d.resource_group_id
        JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
        WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL AND r.started_at IS NOT NULL AND r.terminated_at IS NOT NULL
            AND r.terminated_at > COALESCE(r.last_observed_at, r.started_at)
            AND r.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
    )
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY d.id
LIMIT @lim
FOR UPDATE OF d;

-- name: LockEndedReplicaGroups :exec
-- Waits for the worker to commit the record of an app Service, as the purge of the deployment API.
SELECT r.id
FROM replica_groups r
JOIN deployments d ON d.id = r.deployment_id
WHERE d.id = ANY(@ids::uuid[]) AND d.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY r.id
FOR UPDATE OF r;

-- name: RecheckEndedDeployments :many
-- The condition of LockEndedDeployments, read again under the locks of the rows and their groups.
SELECT d.id
FROM deployments d
WHERE d.id = ANY(@ids::uuid[]) AND d.project_id = @project_id AND d.state = 'terminated'
    AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id)
    AND NOT EXISTS (
        SELECT 1 FROM replica_groups r
        WHERE r.deployment_id = d.id AND (NOT EXISTS (
            SELECT 1 FROM runtime_objects o
            WHERE o.external_kind = 'app_service' AND o.external_id = r.id::text AND o.observed_state = 'deleted'
        ) OR EXISTS (
            SELECT 1 FROM runtime_objects m
            WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = r.id::text
        ))
    )
    AND NOT EXISTS (
        SELECT 1 FROM deployment_group_components c
        JOIN deployment_groups g ON g.id = c.deployment_group_id
        WHERE c.deployment_id = d.id AND g.state <> 'terminated'
    )
    AND NOT EXISTS (
        SELECT 1
        FROM replicas r
        JOIN resource_groups g ON g.id = d.resource_group_id
        JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
        WHERE r.deployment_id = d.id AND r.runtime_id IS NOT NULL AND r.started_at IS NOT NULL AND r.terminated_at IS NOT NULL
            AND r.terminated_at > COALESCE(r.last_observed_at, r.started_at)
            AND r.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
    )
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY d.id;

-- name: EndedSessionGroups :many
SELECT r.session_group_id
FROM replica_groups r
JOIN deployments d ON d.id = r.deployment_id
WHERE d.id = ANY(@ids::uuid[]) AND d.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteEndedServiceRecords :exec
DELETE FROM runtime_objects o
USING replica_groups r, deployments d
WHERE d.id = ANY(@ids::uuid[]) AND d.project_id = @project_id AND r.deployment_id = d.id
    AND o.external_kind = 'app_service' AND o.external_id = r.id::text AND o.observed_state = 'deleted'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteEndedDeployments :execrows
-- The revisions, the replica groups, the replicas and the model deployment go with the row.
DELETE FROM deployments d
WHERE d.id = ANY(@ids::uuid[]) AND d.project_id = @project_id AND d.state = 'terminated'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteEndedSessionGroups :many
-- A session group another replica group names is left to the delete of that group.
DELETE FROM session_groups s
WHERE s.id = ANY(@ids::uuid[])
    AND NOT EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = s.id)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = @project_id AND p.state = 'purging' AND p.desired_state = 'purged')
RETURNING s.id;

-- name: UnreleasedDeployments :many
-- The ended deployments with an ingress no release was asked for: waiting does not end it.
SELECT d.id
FROM deployments d
WHERE d.project_id = @project_id AND d.state = 'terminated'
    AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id AND i.desired_state IS NULL)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY d.id;

-- name: LockUnreleasedDeployment :many
-- The condition of UnreleasedDeployments, read again under the lock of the row.
SELECT d.id
FROM deployments d
WHERE d.id = @id AND d.project_id = @project_id AND d.state = 'terminated'
    AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'deployment' AND i.entity_id = d.id AND i.desired_state IS NULL)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = d.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
FOR UPDATE OF d;

-- name: LockEndedDeploymentGroups :many
SELECT g.id
FROM deployment_groups g
WHERE g.project_id = @project_id AND g.state = 'terminated'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY g.id
LIMIT @lim
FOR UPDATE OF g;

-- name: DeleteEndedDeploymentGroupTokens :exec
-- The access tokens issued to the components of the groups.
DELETE FROM ingress_access_tokens
WHERE id IN (
    SELECT dep.access_token_id
    FROM deployment_groups g
    JOIN deployment_group_components c ON c.deployment_group_id = g.id
    JOIN deployment_group_dependencies dep ON dep.component_id = c.id
    WHERE g.id = ANY(@ids::uuid[]) AND g.project_id = @project_id AND g.state = 'terminated'
        AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
);

-- name: DeleteEndedDeploymentGroups :many
-- The components and their dependencies go with the row. The deployments of the components stay.
DELETE FROM deployment_groups g
WHERE g.id = ANY(@ids::uuid[]) AND g.project_id = @project_id AND g.state = 'terminated'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
RETURNING g.id;

-- name: PhaseFailed :one
-- Whether the last row of the phase after the last state change of the project is a failure.
SELECT EXISTS (
    SELECT 1
    FROM (
        SELECT h.from_state, h.to_state, h.result
        FROM transition_history h
        WHERE h.target_id = @project_id::uuid AND h.target_type = 'project' AND h.category = 'state'
            AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
        ORDER BY h.created_at DESC, h.id DESC
        LIMIT 1
    ) l
    WHERE l.result = 'failure' AND l.from_state = 'purging' AND l.to_state = 'purging'
) AS failed;

-- name: DeleteSessionsCandidates :many
-- The conditions of LockEndedSessions, UnreleasedSessions, LockUnusedSessionGroups and
-- LockProjectSessionTemplates: a project that only waits is not returned.
SELECT p.id
FROM projects p
WHERE p.desired_state = 'purged' AND p.state = 'purging'
    AND (
        EXISTS (
            SELECT 1 FROM sessions s
            WHERE s.project_id = p.id
                AND s.state IN ('terminated', 'cancelled')
                AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id)
                AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
                AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.state = 'terminated' AND k.released_at IS NULL)
                AND NOT EXISTS (
                    SELECT 1
                    FROM kernels k
                    JOIN resource_groups g ON g.id = s.resource_group_id
                    JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
                    WHERE k.session_id = s.id AND s.user_id IS NOT NULL AND k.started_at IS NOT NULL AND k.terminated_at IS NOT NULL
                        AND k.terminated_at > COALESCE(k.last_observed_at, k.started_at)
                        AND k.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
                )
                AND NOT EXISTS (SELECT 1 FROM session_dependencies d JOIN sessions w ON w.id = d.session_id
                    WHERE d.depends_on = s.id AND w.state IN ('pending', 'stopped'))
        )
        OR EXISTS (
            SELECT 1 FROM sessions s
            WHERE s.project_id = p.id AND s.state IN ('terminated', 'cancelled')
                AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id AND i.desired_state IS NULL)
        )
        OR EXISTS (
            SELECT 1 FROM session_groups g
            WHERE g.project_id = p.id
                AND NOT EXISTS (SELECT 1 FROM sessions x WHERE x.session_group_id = g.id)
                AND NOT EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id)
        )
        OR EXISTS (SELECT 1 FROM session_templates t WHERE t.project_id = p.id)
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = p.id AND h.target_type = 'project' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'delete_sessions')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = p.state AND l.to_state = p.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY p.id
LIMIT @lim;

-- name: LockEndedSessions :many
-- The sessions to delete, in the order of the ids. A finished session is not started again. The
-- row lock holds off a new kernel, ingress and dependency. A session is kept while its
-- address or app Service is not closed, while the release of an ended kernel is not recorded,
-- while the fair share observation has a kernel of it to record (ObserveTerminated of the fair
-- share store) and while a pending or stopped session depends on it.
-- A session another transaction holds is skipped and deleted by a later run: the delete of a
-- deployment updates the sessions of its replicas (ON DELETE SET NULL) in the order of the
-- replicas, and waiting here in the order of the ids could deadlock with it.
SELECT s.id
FROM sessions s
WHERE s.project_id = @project_id
    AND s.state IN ('terminated', 'cancelled')
    AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id)
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
    AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.state = 'terminated' AND k.released_at IS NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM kernels k
        JOIN resource_groups g ON g.id = s.resource_group_id
        JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
        WHERE k.session_id = s.id AND s.user_id IS NOT NULL AND k.started_at IS NOT NULL AND k.terminated_at IS NOT NULL
            AND k.terminated_at > COALESCE(k.last_observed_at, k.started_at)
            AND k.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
    )
    AND NOT EXISTS (SELECT 1 FROM session_dependencies d JOIN sessions w ON w.id = d.session_id
        WHERE d.depends_on = s.id AND w.state IN ('pending', 'stopped'))
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY s.id
LIMIT @lim
FOR UPDATE OF s SKIP LOCKED;

-- name: CountEndedSessionKernels :many
SELECT k.session_id, count(*)::int AS kernel_count
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
GROUP BY k.session_id;

-- name: LockEndedSessionKernels :exec
-- Waits for a fair share observation that holds a kernel, in the order of the ids.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY k.id
FOR UPDATE OF k;

-- name: RecheckEndedSessions :many
-- The condition of LockEndedSessions, read again under the locks of the sessions and kernels.
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id
    AND s.state IN ('terminated', 'cancelled')
    AND NOT EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id)
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
    AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.state = 'terminated' AND k.released_at IS NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM kernels k
        JOIN resource_groups g ON g.id = s.resource_group_id
        JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
        WHERE k.session_id = s.id AND s.user_id IS NOT NULL AND k.started_at IS NOT NULL AND k.terminated_at IS NOT NULL
            AND k.terminated_at > COALESCE(k.last_observed_at, k.started_at)
            AND k.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
    )
    AND NOT EXISTS (SELECT 1 FROM session_dependencies d JOIN sessions w ON w.id = d.session_id
        WHERE d.depends_on = s.id AND w.state IN ('pending', 'stopped'))
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY s.id;

-- name: DeleteEndedKernelObjects :exec
-- The records of what the runtime reported of the kernels.
DELETE FROM runtime_objects o
USING kernels k, sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id AND k.session_id = s.id
    AND o.external_kind = 'kernel' AND o.external_id = k.id::text
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteEndedKernels :execrows
-- The allocations, the devices and the app requests go with the row. The usage records stay.
DELETE FROM kernels k
USING sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id AND k.session_id = s.id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: DeleteEndedSessions :execrows
-- The kernel groups, the dependencies, the designated agents, the idle checks and the apps go
-- with the row.
DELETE FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.project_id = @project_id AND s.state IN ('terminated', 'cancelled')
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged');

-- name: UnreleasedSessions :many
-- The ended sessions with an ingress no release was asked for: waiting does not end it.
SELECT s.id
FROM sessions s
WHERE s.project_id = @project_id AND s.state IN ('terminated', 'cancelled')
    AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id AND i.desired_state IS NULL)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY s.id;

-- name: LockUnreleasedSession :many
-- The condition of UnreleasedSessions, read again under the lock of the row.
SELECT s.id
FROM sessions s
WHERE s.id = @id AND s.project_id = @project_id AND s.state IN ('terminated', 'cancelled')
    AND EXISTS (SELECT 1 FROM ingresses i WHERE i.entity_type = 'session' AND i.entity_id = s.id AND i.desired_state IS NULL)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = s.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
FOR UPDATE OF s;

-- name: LockUnusedSessionGroups :many
-- The session groups no session and no replica group names.
SELECT g.id
FROM session_groups g
WHERE g.project_id = @project_id
    AND NOT EXISTS (SELECT 1 FROM sessions x WHERE x.session_group_id = g.id)
    AND NOT EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY g.id
LIMIT @lim
FOR UPDATE OF g;

-- name: DeleteUnusedSessionGroups :many
DELETE FROM session_groups g
WHERE g.id = ANY(@ids::uuid[]) AND g.project_id = @project_id
    AND NOT EXISTS (SELECT 1 FROM sessions x WHERE x.session_group_id = g.id)
    AND NOT EXISTS (SELECT 1 FROM replica_groups r WHERE r.session_group_id = g.id)
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
RETURNING g.id;

-- name: LockProjectSessionTemplates :many
SELECT t.id
FROM session_templates t
WHERE t.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = t.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
ORDER BY t.id
LIMIT @lim
FOR UPDATE OF t;

-- name: DeletePurgingSessionTemplates :many
-- The kernel groups, the agents and the ingress frontends of the templates go with the rows.
DELETE FROM session_templates t
WHERE t.id = ANY(@ids::uuid[]) AND t.project_id = @project_id
    AND EXISTS (SELECT 1 FROM projects p WHERE p.id = t.project_id AND p.state = 'purging' AND p.desired_state = 'purged')
RETURNING t.id;
