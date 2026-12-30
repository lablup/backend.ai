-- The queries of the worker store of the deployment Machines (deployment, replica group and
-- replica). A step or an action has one query that serves both its candidates (ids NULL, the
-- backoff of its phase, a limit) and the check inside the transaction of its transition (the
-- ids of the batch, no backoff): the state and the condition are literals so the partial indexes
-- of the state serve them. The backoff reads the last row of the phase after the last state
-- change of the target.


-- name: CurrentDeployments :many
SELECT d.id, d.state, d.desired_state
FROM deployments d
WHERE d.id = ANY(@ids::uuid[]);

-- name: StepBeginDeployingPending :many
SELECT d.id
FROM deployments d
WHERE d.state = 'pending' AND d.desired_state = 'ready' AND d.target_revision_id IS NOT NULL
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_deploying')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepBeginDeployingReady :many
SELECT d.id
FROM deployments d
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
WHERE d.state = 'ready' AND d.desired_state = 'ready' AND d.target_revision_id IS NOT NULL
    AND d.target_revision_id IS DISTINCT FROM pg.current_revision_id
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_deploying')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepBeginRollingBack :many
SELECT d.id
FROM deployments d
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
WHERE d.state = 'deploying' AND d.desired_state = 'ready' AND d.target_revision_id IS NOT NULL
    AND d.target_revision_id IS DISTINCT FROM pg.current_revision_id
    AND d.state_changed_at + make_interval(secs => d.deploying_timeout_seconds) <= now()
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_rolling_back')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepFinishDeploying :many
SELECT d.id
FROM deployments d
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
WHERE d.state = 'deploying' AND d.desired_state = 'ready' AND d.target_revision_id = pg.current_revision_id
    AND pg.state = 'ready' AND d.target_replica_group_id IS NULL
    AND NOT EXISTS (SELECT 1 FROM replica_groups o WHERE o.deployment_id = d.id AND o.id IS DISTINCT FROM d.primary_replica_group_id AND o.state <> 'terminated')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_deploying')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepFinishRollingBack :many
SELECT d.id
FROM deployments d
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
WHERE d.state = 'rolling_back' AND d.desired_state = 'ready' AND pg.state = 'ready'
    AND d.target_replica_group_id IS NULL
    AND NOT EXISTS (SELECT 1 FROM replica_groups o WHERE o.deployment_id = d.id AND o.id IS DISTINCT FROM d.primary_replica_group_id AND o.state <> 'terminated')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_rolling_back')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepBeginTerminating :many
SELECT d.id
FROM deployments d
WHERE d.state IN ('pending', 'deploying', 'rolling_back', 'ready') AND d.state = @from_state::text
    AND d.desired_state = 'terminated' AND d.force_requested_at IS NULL
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepFinishTerminating :many
SELECT d.id
FROM deployments d
WHERE d.state = 'terminating' AND d.desired_state = 'terminated' AND d.force_requested_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM replica_groups o WHERE o.deployment_id = d.id AND o.state <> 'terminated')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: StepForce :many
SELECT d.id
FROM deployments d
WHERE d.state IN ('pending', 'deploying', 'rolling_back', 'ready', 'terminating') AND d.state = @from_state::text
    AND d.desired_state = 'terminated' AND d.force_requested_at IS NOT NULL
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'force')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: LockDeployments :many
SELECT d.id
FROM deployments d
WHERE d.id = ANY(@ids::uuid[]) AND d.state = @from_state::text AND d.desired_state = @desired_state::text
ORDER BY d.id
FOR NO KEY UPDATE;

-- name: MoveDeployments :many
UPDATE deployments d
SET state = @to_state::text,
    state_changed_at = now(),
    updated_at = now(),
    target_revision_id = CASE
        WHEN d.state = 'rolling_back' AND @to_state::text = 'ready'
            THEN (SELECT g.current_revision_id FROM replica_groups g WHERE g.id = d.primary_replica_group_id)
        ELSE d.target_revision_id
    END,
    target_replica_group_id = CASE WHEN @to_state::text IN ('terminating', 'terminated') THEN NULL ELSE d.target_replica_group_id END,
    primary_replica_group_id = CASE WHEN @to_state::text = 'terminated' THEN NULL ELSE d.primary_replica_group_id END,
    terminated_at = CASE WHEN @to_state::text = 'terminated' THEN now() ELSE d.terminated_at END
WHERE d.id = ANY(@ids::uuid[]) AND d.state = @from_state::text
RETURNING d.id;

-- name: ForceGroups :many
WITH old AS (
    SELECT g.id, g.state
    FROM replica_groups g
    WHERE g.deployment_id = ANY(@deployment_ids::uuid[]) AND g.state <> 'terminated'
    ORDER BY g.id
    FOR NO KEY UPDATE
)
UPDATE replica_groups g
SET state = 'terminated', state_changed_at = now(), updated_at = now(),
    current_revision_id = NULL, target_revision_id = NULL,
    desired_current_replica_count = 0, desired_target_replica_count = 0, traffic_weight = 0
FROM old
WHERE g.id = old.id
RETURNING g.id, old.state AS from_state, g.session_group_id;

-- name: ForceReplicas :many
WITH old AS (
    SELECT r.id, r.state
    FROM replicas r
    WHERE r.deployment_id = ANY(@deployment_ids::uuid[]) AND r.state <> 'terminated'
    ORDER BY r.id
    FOR NO KEY UPDATE
)
UPDATE replicas r
SET state = 'terminated', traffic = 'inactive', state_changed_at = now(), updated_at = now()
FROM old
WHERE r.id = old.id
RETURNING r.id, old.state AS from_state;

-- name: UnfinishedSessionsOfReplicas :many
SELECT s.id
FROM sessions s
WHERE s.replica_id = ANY(@replica_ids::uuid[]) AND s.state NOT IN ('terminated', 'cancelled')
ORDER BY s.id;

-- name: SoftDeleteSessionGroups :exec
UPDATE session_groups
SET deleted_at = COALESCE(deleted_at, now()), updated_at = now()
WHERE id = ANY(@ids::uuid[]);

-- name: PrepareTargets :many
SELECT d.id, d.target_revision_id, d.project_id, d.owner_id, d.strategy,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas,
    pg.id AS primary_group_id, pg.current_revision_id,
    tg.id AS target_group_id,
    (d.strategy = 'rolling' OR pg.current_revision_id IS NULL) AS in_place
FROM deployments d
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
LEFT JOIN replica_groups tg ON tg.id = d.target_replica_group_id
WHERE d.state = 'deploying' AND d.desired_state = 'ready' AND d.target_revision_id IS NOT NULL
    AND (
        ((d.strategy = 'rolling' OR pg.current_revision_id IS NULL) AND pg.target_revision_id IS NOT NULL
            AND pg.target_revision_id <> d.target_revision_id)
        OR (d.strategy <> 'rolling' AND pg.current_revision_id IS NOT NULL
            AND ((tg.id IS NOT NULL AND COALESCE(tg.target_revision_id, tg.current_revision_id) IS DISTINCT FROM d.target_revision_id)
                OR (tg.id IS NULL AND d.target_revision_id IS DISTINCT FROM pg.current_revision_id)))
    )
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT d.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'prepare_target')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: LockDeploying :many
SELECT d.id
FROM deployments d
WHERE d.id = ANY(@ids::uuid[]) AND d.state = @state::text AND d.desired_state = 'ready'
ORDER BY d.id
FOR NO KEY UPDATE;

-- name: RetargetGroup :exec
UPDATE replica_groups g
SET target_revision_id = CASE WHEN g.current_revision_id IS NOT DISTINCT FROM @target_revision::uuid THEN NULL ELSE @target_revision::uuid END,
    desired_current_replica_count = CASE WHEN g.current_revision_id IS NOT DISTINCT FROM @target_revision::uuid THEN @replicas::int ELSE g.desired_current_replica_count END,
    desired_target_replica_count = 0,
    state_changed_at = now(), updated_at = now()
WHERE g.id = @id;

-- name: RestartDeployingClock :exec
UPDATE deployments
SET state_changed_at = now(), updated_at = now()
WHERE id = @id;

-- name: ClearTargetGroup :exec
UPDATE deployments
SET target_replica_group_id = NULL, state_changed_at = now(), updated_at = now()
WHERE id = @id;

-- name: InsertSessionGroup :one
INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
VALUES (@project_id, @owner_id, 'spread', 'preferred')
RETURNING id;

-- name: InsertTargetReplicaGroup :one
INSERT INTO replica_groups (deployment_id, target_revision_id, desired_current_replica_count, desired_target_replica_count,
    traffic_weight, session_group_id, state, state_changed_at)
VALUES (@deployment_id, @target_revision_id, 0, @replicas::int, 0, @session_group_id, 'deploying', now())
RETURNING id;

-- name: SetTargetGroup :exec
UPDATE deployments
SET target_replica_group_id = @group_id, state_changed_at = now(), updated_at = now()
WHERE id = @id;

-- name: TrafficTargets :many
SELECT d.id, d.strategy, d.strategy_settings, pg.id AS primary_group_id, tg.id AS target_group_id, tg.traffic_weight,
    extract(epoch FROM now() - tg.state_changed_at)::float8 AS ready_seconds,
    extract(epoch FROM now() - since.at)::float8 AS change_seconds
FROM deployments d
JOIN replica_groups tg ON tg.id = d.target_replica_group_id
LEFT JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
CROSS JOIN LATERAL (
    -- When the present ratio was applied, the start of the ratio 0 of a new group. A ratio with
    -- no recorded time, since no write of an address was left to record it, counts from its write
    -- or from the last change of the state of a frontend, a release included.
    SELECT (CASE
        WHEN tg.traffic_weight_changed_at IS NULL THEN tg.state_changed_at
        WHEN d.traffic_applied_at >= tg.traffic_weight_changed_at THEN d.traffic_applied_at
        ELSE GREATEST(tg.traffic_weight_changed_at, (
            SELECT max(f.changed_at) FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
            WHERE b.entity_type = 'deployment' AND b.entity_id = d.id))
    END)::timestamptz AS at
) since
WHERE d.state = 'deploying' AND d.desired_state = 'ready' AND tg.state = 'ready'
    AND (tg.traffic_weight = 100
        -- The ratio does not move on while an ingress frontend waits to apply.
        OR (NOT EXISTS (
                SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
                WHERE b.entity_type = 'deployment' AND b.entity_id = d.id)
            AND ((d.strategy = 'canary'
                    AND since.at + make_interval(secs => COALESCE((d.strategy_settings ->> 'step_interval_seconds')::int, 0)) <= now())
                OR (d.strategy = 'blue_green' AND COALESCE(d.strategy_settings ->> 'auto_promote', 'false') = 'true'
                    AND tg.state_changed_at
                        + make_interval(secs => COALESCE((d.strategy_settings ->> 'promote_delay_seconds')::int, 0)) <= now()))))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT d.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'shift_traffic')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: SetGroupWeight :exec
UPDATE replica_groups
SET traffic_weight = @weight::int, traffic_weight_changed_at = now(), updated_at = now()
WHERE id = @id;

-- name: SwitchPrimaryGroup :exec
UPDATE deployments
SET primary_replica_group_id = target_replica_group_id, target_replica_group_id = NULL, updated_at = now()
WHERE id = @id;

-- name: RollbackTargets :many
SELECT d.id, d.primary_replica_group_id, d.target_replica_group_id
FROM deployments d
WHERE d.state = 'rolling_back' AND d.desired_state = 'ready' AND d.target_replica_group_id IS NOT NULL
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT d.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'rollback_traffic')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: DropTargetGroup :exec
UPDATE deployments
SET target_replica_group_id = NULL, updated_at = now()
WHERE id = @id;

-- name: AutoScaleTargets :many
SELECT d.id
FROM deployments d
JOIN replica_groups pg ON pg.id = d.primary_replica_group_id
WHERE d.state IN ('ready', 'deploying') AND d.state = @from_state::text AND d.desired_state = 'ready'
    AND pg.current_revision_id IS NOT NULL
    AND EXISTS (
        SELECT 1 FROM deployment_auto_scaling_rules r
        WHERE r.deployment_id = d.id AND (r.last_triggered_at IS NULL OR r.last_triggered_at + make_interval(secs => r.cooldown_seconds) <= now())
    )
    AND (sqlc.narg(ids)::uuid[] IS NULL OR d.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT d.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'auto_scale')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: AutoScaleRules :many
SELECT r.id, r.deployment_id, r.metric_preset_id, (r.min_threshold IS NOT NULL)::bool AS has_min, COALESCE(r.min_threshold, 0)::float8 AS min_threshold,
    (r.max_threshold IS NOT NULL)::bool AS has_max, COALESCE(r.max_threshold, 0)::float8 AS max_threshold,
    r.step_size, r.min_replicas, r.max_replicas,
    (r.last_triggered_at IS NULL OR r.last_triggered_at + make_interval(secs => r.cooldown_seconds) <= now())::bool AS cooled_down,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas
FROM deployment_auto_scaling_rules r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.deployment_id = ANY(@deployment_ids::uuid[])
ORDER BY r.deployment_id, r.created_at, r.id;

-- name: AutoScaleMetricPresets :many
SELECT id, target_type, metric_name, query_template, filter_labels, group_labels
FROM metric_presets
WHERE id = ANY(@ids::uuid[]);

-- name: ApplyAutoScale :execrows
UPDATE deployments d
SET desired_replica_count = @replicas::int, updated_at = now()
WHERE d.id = @id AND d.state IN ('ready', 'deploying') AND d.desired_state = 'ready'
    AND COALESCE(d.desired_replica_count, d.replica_count) = @expected::int;

-- name: TouchAutoScaleRule :exec
UPDATE deployment_auto_scaling_rules
SET last_triggered_at = now(), updated_at = now()
WHERE id = @id;

-- name: CurrentReplicaGroups :many
SELECT g.id, g.state
FROM replica_groups g
WHERE g.id = ANY(@ids::uuid[]);

-- name: GroupStepBeginDeploying :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'ready' AND d.primary_replica_group_id = g.id AND d.state = 'deploying' AND d.desired_state = 'ready'
    AND d.target_revision_id IS NOT NULL AND (d.strategy = 'rolling' OR g.current_revision_id IS NULL)
    AND g.current_revision_id IS DISTINCT FROM d.target_revision_id AND g.target_revision_id IS NULL
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_deploying')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupStepFinishDeploying :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'deploying' AND d.state NOT IN ('rolling_back', 'terminating', 'terminated')
    AND (g.id = d.primary_replica_group_id OR g.id = d.target_replica_group_id) AND (
        (g.target_revision_id IS NOT NULL AND g.desired_target_replica_count = COALESCE(d.desired_replica_count, d.replica_count) AND g.desired_current_replica_count = 0
            AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.target_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) = 0)
        OR (g.target_revision_id IS NULL AND g.desired_current_replica_count = COALESCE(d.desired_replica_count, d.replica_count)
            AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id) = COALESCE(d.desired_replica_count, d.replica_count))
    )
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_deploying')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupStepFinishRollingBack :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'deploying' AND d.state = 'rolling_back' AND d.primary_replica_group_id = g.id
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_rolling_back')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupStepBeginTerminating :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state IN ('deploying', 'ready') AND g.state = @from_state::text
    AND (d.state IN ('terminating', 'terminated')
        -- A group the rollout dropped keeps its replicas while an ingress frontend waits to
        -- apply the ratio that took its requests.
        OR (g.id IS DISTINCT FROM d.primary_replica_group_id AND g.id IS DISTINCT FROM d.target_replica_group_id
            AND NOT EXISTS (
                SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
                WHERE b.entity_type = 'deployment' AND b.entity_id = d.id)))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupStepFinishTerminating :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'terminating'
    AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.state <> 'terminated')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: LockReplicaGroups :many
SELECT g.id
FROM replica_groups g
WHERE g.id = ANY(@ids::uuid[]) AND g.state = @from_state::text
ORDER BY g.id
FOR NO KEY UPDATE;

-- name: MoveGroupsToDeploying :many
UPDATE replica_groups g
SET state = 'deploying', target_revision_id = d.target_revision_id, state_changed_at = now(), updated_at = now()
FROM deployments d
WHERE g.id = ANY(@ids::uuid[]) AND g.state = 'ready' AND d.primary_replica_group_id = g.id
RETURNING g.id;

-- name: MoveGroupsToReady :many
UPDATE replica_groups g
SET state = 'ready',
    current_revision_id = COALESCE(g.target_revision_id, g.current_revision_id),
    target_revision_id = NULL,
    desired_current_replica_count = COALESCE(d.desired_replica_count, d.replica_count),
    desired_target_replica_count = 0,
    state_changed_at = now(), updated_at = now()
FROM deployments d
WHERE g.id = ANY(@ids::uuid[]) AND g.state = 'deploying' AND d.id = g.deployment_id
RETURNING g.id;

-- name: MoveGroupsToReadyRolledBack :many
UPDATE replica_groups g
SET state = 'ready',
    target_revision_id = NULL,
    desired_current_replica_count = CASE WHEN g.current_revision_id IS NULL THEN 0 ELSE COALESCE(d.desired_replica_count, d.replica_count) END,
    desired_target_replica_count = 0,
    state_changed_at = now(), updated_at = now()
FROM deployments d
WHERE g.id = ANY(@ids::uuid[]) AND g.state = 'deploying' AND d.id = g.deployment_id
RETURNING g.id;

-- name: MoveGroupsToTerminating :many
UPDATE replica_groups g
SET state = 'terminating', desired_current_replica_count = 0, desired_target_replica_count = 0, traffic_weight = 0,
    state_changed_at = now(), updated_at = now()
WHERE g.id = ANY(@ids::uuid[]) AND g.state = @from_state::text
RETURNING g.id;

-- name: MoveGroupsToTerminated :many
UPDATE replica_groups g
SET state = 'terminated', current_revision_id = NULL, target_revision_id = NULL,
    state_changed_at = now(), updated_at = now()
WHERE g.id = ANY(@ids::uuid[]) AND g.state = 'terminating'
RETURNING g.id, g.session_group_id;

-- name: GroupStepTargets :many
SELECT g.id, (g.current_revision_id IS NOT NULL)::bool AS has_current, g.desired_current_replica_count, g.desired_target_replica_count,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas, d.strategy, d.strategy_settings,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)::int AS live_current
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'deploying' AND g.target_revision_id IS NOT NULL
    AND NOT (g.desired_current_replica_count = 0 AND g.desired_target_replica_count = COALESCE(d.desired_replica_count, d.replica_count))
    -- A lost replica of the current revision is not made again: the step counts it as gone.
    AND g.desired_current_replica_count >= (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)
    AND g.desired_target_replica_count = (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)
    AND g.desired_target_replica_count = (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.target_revision_id)
    AND d.state IN ('deploying')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT g.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'step')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: SetGroupCounts :exec
UPDATE replica_groups
SET desired_current_replica_count = @current::int, desired_target_replica_count = @target::int, updated_at = now()
WHERE id = @id;

-- name: GroupAlignTargets :many
SELECT g.id, COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'ready' AND d.primary_replica_group_id = g.id AND d.desired_state = 'ready'
    AND g.current_revision_id IS NOT NULL
    AND (g.desired_current_replica_count <> COALESCE(d.desired_replica_count, d.replica_count) OR g.desired_target_replica_count <> 0)
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT g.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'align')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupScaleTargets :many
SELECT g.id
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state IN ('deploying', 'ready') AND g.state = @from_state::text AND d.desired_state = 'ready'
    AND (g.id = d.primary_replica_group_id OR g.id = d.target_replica_group_id)
    AND (
        ((g.state = 'ready' OR g.target_revision_id IS NULL) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) <>
            CASE WHEN EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = g.current_revision_id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = m.deployment_revision_id))
                THEN LEAST(g.desired_current_replica_count, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)) ELSE g.desired_current_replica_count END)
        -- While the target revision is unfilled the replicas of the current one stay.
        OR (g.state = 'deploying' AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) >
            GREATEST(g.desired_current_replica_count,
                CASE WHEN EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = g.target_revision_id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = m.deployment_revision_id))
                    THEN LEAST((SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id), COALESCE(d.desired_replica_count, d.replica_count)) ELSE 0 END))
        OR (g.target_revision_id IS NOT NULL AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id) <>
            CASE WHEN EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = g.target_revision_id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = m.deployment_revision_id))
                THEN LEAST(g.desired_target_replica_count, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)) ELSE g.desired_target_replica_count END)
        -- A replica that did not declare the ports of its revision is replaced.
        OR (g.target_revision_id IS NULL AND EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
            AND EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.revision_id)))
    )
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(after)::uuid IS NULL OR g.id > sqlc.narg(after)::uuid)
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT g.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'scale')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: GroupScaleFacts :many
SELECT g.id, g.deployment_id, g.state, g.current_revision_id, g.target_revision_id,
    g.desired_current_replica_count, g.desired_target_replica_count, g.session_group_id,
    d.domain_id, d.project_id, d.owner_id, d.resource_group_id, d.agent_selection_policy, d.strategy, d.strategy_settings,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id)::int AS serving_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
        AND EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.revision_id))::int AS undeclared_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
        AND EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.revision_id))::int AS undeclared_serving_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)::int AS live_current, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)::int AS live_target,
    -- A model revision main made gets no replica until the worker fills its ports and its command.
    EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = g.current_revision_id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = m.deployment_revision_id)) AS current_unfilled,
    EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = g.target_revision_id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = m.deployment_revision_id)) AS target_unfilled,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.id = ANY(@ids::uuid[]) AND g.state = @from_state::text AND d.desired_state = 'ready'
ORDER BY g.id;

-- name: ScaleVictims :many
SELECT r.id, r.state
FROM replicas r
WHERE r.replica_group_id = @group_id AND r.state IN ('creating', 'running')
    AND r.revision_id IS NOT DISTINCT FROM sqlc.narg(revision_id)::uuid
    AND (sqlc.narg(ports_declared)::boolean IS NULL OR r.ports_declared = sqlc.narg(ports_declared)::boolean)
ORDER BY (r.state = 'running' AND r.traffic = 'active'), r.created_at, r.id
LIMIT @lim;

-- name: RolloutDeploymentsOfReplicas :many
-- The deployments of the replicas of ids that move their traffic to a target replica group.
SELECT DISTINCT d.id
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.id = ANY(@ids::uuid[]) AND d.target_replica_group_id IS NOT NULL;

-- name: DeploymentsOfGroups :many
SELECT DISTINCT deployment_id
FROM replica_groups
WHERE id = ANY(@ids::uuid[]);

-- name: StopReplicas :many
WITH old AS (
    SELECT r.id, r.state
    FROM replicas r
    WHERE r.id = ANY(@ids::uuid[]) AND r.state IN ('creating', 'running')
    ORDER BY r.id
    FOR NO KEY UPDATE
)
UPDATE replicas r
SET state = 'terminating', traffic = 'inactive', state_changed_at = now(), updated_at = now()
FROM old
WHERE r.id = old.id
RETURNING r.id, old.state AS from_state;

-- name: InsertReplica :one
INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, ports_declared)
VALUES (@deployment_id, @replica_group_id, @revision_id, 'creating', now(), 'inactive',
    EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = @revision_id))
RETURNING id;

-- name: ScaleAgents :many
SELECT a.agent_id
FROM agent_deployment_relations a
WHERE a.deployment_id = @deployment_id
ORDER BY a.agent_id;

-- name: RevisionForSession :one
SELECT v.id, v.image_id, v.cluster_mode, v.cluster_size, v.environ, v.resource_opts, v.startup_command, v.bootstrap_script,
    v.callback_url, v.device_model_id, v.cuda_devices
FROM deployment_revisions v
WHERE v.id = @id;

-- name: RevisionSlots :many
SELECT s.resource_slot_type_id, s.quantity::text AS quantity
FROM deployment_revision_resource_slots s
WHERE s.deployment_revision_id = @revision_id
ORDER BY s.resource_slot_type_id;

-- name: RevisionMounts :many
SELECT m.vfolder_id, m.mount_destination, m.subpath, m.mount_permission
FROM deployment_revision_mounts m
WHERE m.deployment_revision_id = @revision_id
ORDER BY m.id;

-- name: FailedTargets :many
SELECT t.id::uuid AS id
FROM unnest(@ids::uuid[]) AS t(id)
WHERE EXISTS (
    SELECT 1
    FROM (
        SELECT h.from_state, h.to_state, h.result
        FROM transition_history h
        WHERE h.target_id = t.id AND h.target_type = @target_type::text AND h.category = 'state'
            AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
        ORDER BY h.created_at DESC, h.id DESC
        LIMIT 1
    ) l
    WHERE l.result = 'failure' AND l.from_state = @state::text AND l.to_state = @state::text
)
ORDER BY t.id;

-- name: CurrentReplicas :many
SELECT r.id, r.state
FROM replicas r
WHERE r.id = ANY(@ids::uuid[]);

-- name: ReplicaStepBeginRunning :many
SELECT r.id
FROM replicas r
WHERE r.state = 'creating' AND EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state = 'running')
    AND (sqlc.narg(ids)::uuid[] IS NULL OR r.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_running')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaStepFailCreating :many
SELECT r.id
FROM replicas r
WHERE r.state = 'creating' AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminated', 'cancelled'))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR r.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'fail_creating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaStepBeginTerminating :many
SELECT r.id, NOT (g.state IN ('terminating', 'terminated') OR (r.revision_id IS DISTINCT FROM g.current_revision_id AND r.revision_id IS DISTINCT FROM g.target_revision_id)) AS failed
FROM replicas r
JOIN replica_groups g ON g.id = r.replica_group_id
WHERE r.state IN ('creating', 'running') AND r.state = @from_state::text AND (
        (r.state = 'creating' AND (g.state IN ('terminating', 'terminated') OR (r.revision_id IS DISTINCT FROM g.current_revision_id AND r.revision_id IS DISTINCT FROM g.target_revision_id))
            AND EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminated', 'cancelled'))
            AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state = 'running'))
        OR (r.state = 'running' AND ((g.state IN ('terminating', 'terminated') OR (r.revision_id IS DISTINCT FROM g.current_revision_id AND r.revision_id IS DISTINCT FROM g.target_revision_id)) OR (r.state = 'running' AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('stopping', 'stopped', 'terminating', 'terminated', 'cancelled'))))))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR r.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaStepFinishTerminating :many
SELECT r.id
FROM replicas r
WHERE r.state = 'terminating' AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminated', 'cancelled'))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR r.id = ANY(sqlc.narg(ids)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_terminating')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaHealthCandidates :many
SELECT r.id
FROM replicas r
JOIN deployment_revisions v ON v.id = r.revision_id
WHERE r.state = 'running' AND v.health_check_port IS NOT NULL
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT r.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'observe_health')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaHealthTargets :many
-- The main kernel of the live session of each running replica of ids: the one that serves the
-- application, and the only one with its health check.
SELECT r.id, k.id AS kernel_id, a.execution_environment_id
FROM replicas r
JOIN sessions s ON s.replica_id = r.id AND s.state NOT IN ('terminating', 'terminated', 'cancelled')
JOIN kernels k ON k.session_id = s.id AND k.is_current AND k.local_rank = 0
JOIN kernel_groups g ON g.id = k.kernel_group_id AND g.role = 'main'
JOIN agents a ON a.id = k.agent_id
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'running';

-- name: ReplicaLabelCandidates :many
-- The replicas of the state with a live session whose Pod is not recorded to have the label of
-- their traffic. The values are deployment.TrafficLabelReceiving and TrafficLabelNotReceiving.
SELECT r.id
FROM replicas r
LEFT JOIN runtime_objects o ON o.external_kind = @label_kind::text AND o.external_id = r.id::text
WHERE r.state IN ('running', 'terminating') AND r.state = @from_state::text
    AND EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminating', 'terminated', 'cancelled'))
    AND o.observed_state IS DISTINCT FROM (CASE WHEN r.state = 'running' AND r.traffic = 'active' THEN 'receiving' ELSE 'not_receiving' END)
    -- A running replica that takes no traffic and was never labelled has no label to remove.
    AND (o.observed_state IS NOT NULL OR NOT (r.state = 'running' AND r.traffic = 'inactive'))
    -- While a write of the other label is not confirmed, it may still reach the Pod, so the
    -- replica waits for it.
    AND NOT EXISTS (
        SELECT 1 FROM runtime_objects w
        WHERE w.external_kind = @label_kind::text AND w.external_id = r.id::text
            AND w.observed_state = (CASE WHEN r.state = 'running' AND r.traffic = 'active' THEN 'writing_not_receiving' ELSE 'writing' END)
            AND w.observed_at + make_interval(secs => sqlc.arg(hold_seconds)::float8) > now()
    )
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT r.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'label_traffic')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: ReplicaLabelTarget :many
-- The main kernel of the live session of the replica, when it has one on an agent. A replica
-- with an unconfirmed write of the other label has no row, nor a running one that takes no
-- traffic and was never labelled.
SELECT r.id, r.replica_group_id, (r.state = 'running' AND r.traffic = 'active')::boolean AS receiving,
    k.id AS kernel_id, a.execution_environment_id
FROM replicas r
JOIN sessions s ON s.replica_id = r.id AND s.state NOT IN ('terminating', 'terminated', 'cancelled')
LEFT JOIN kernels k ON k.session_id = s.id AND k.is_current AND k.local_rank = 0 AND k.agent_id IS NOT NULL
    AND EXISTS (SELECT 1 FROM kernel_groups g WHERE g.id = k.kernel_group_id AND g.role = 'main')
LEFT JOIN agents a ON a.id = k.agent_id
WHERE r.id = @id AND r.state = @from_state::text
    AND (NOT (r.state = 'running' AND r.traffic = 'inactive') OR EXISTS (
        SELECT 1 FROM runtime_objects n
        WHERE n.external_kind = @label_kind::text AND n.external_id = r.id::text AND n.observed_state IS NOT NULL
    ))
    -- While a write of the other label is not confirmed, it may still reach the Pod, so the
    -- replica waits for it.
    AND NOT EXISTS (
        SELECT 1 FROM runtime_objects w
        WHERE w.external_kind = @label_kind::text AND w.external_id = r.id::text
            AND w.observed_state = (CASE WHEN r.state = 'running' AND r.traffic = 'active' THEN 'writing_not_receiving' ELSE 'writing' END)
            AND w.observed_at + make_interval(secs => sqlc.arg(hold_seconds)::float8) > now()
    );

-- name: LockUnfinishedReplicas :many
SELECT r.id, r.state
FROM replicas r
WHERE r.id = ANY(@ids::uuid[]) AND r.state <> 'terminated'
ORDER BY r.id
FOR NO KEY UPDATE;

-- name: LabelMarkHeld :one
-- Whether the label object of the replica still has the unconfirmed value written at the time.
SELECT EXISTS (
    SELECT 1 FROM runtime_objects
    WHERE external_kind = @label_kind::text AND external_id = @external_id::text
        AND observed_state = @observed_state::text AND observed_at = @observed_at::timestamptz
)::boolean AS held;

-- name: DatabaseClock :one
SELECT clock_timestamp()::timestamptz AS at;

-- name: ReplicaHealthRecorded :many
-- The health state each running replica of ids has, empty before the first report, and its
-- traffic. A replica with no health check object has no row.
SELECT o.target_id, COALESCE(o.observed_state, '')::text AS observed_state, r.traffic
FROM runtime_objects o
JOIN replicas r ON r.id = o.target_id AND r.state = 'running'
WHERE o.external_kind = @health_kind::text AND o.target_type = 'replica' AND o.target_id = ANY(@ids::uuid[]);

-- name: SetReplicaTraffic :many
-- The running replicas of ids take traffic when they are in healthy_ids, and do not otherwise.
-- Returns the ones it changed.
UPDATE replicas r
SET traffic = CASE WHEN r.id = ANY(@healthy_ids::uuid[]) THEN 'active' ELSE 'inactive' END, updated_at = now()
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'running'
    AND r.traffic <> CASE WHEN r.id = ANY(@healthy_ids::uuid[]) THEN 'active' ELSE 'inactive' END
RETURNING r.id;

-- name: LockReplicas :many
SELECT r.id
FROM replicas r
WHERE r.id = ANY(@ids::uuid[]) AND r.state = @from_state::text
ORDER BY r.id
FOR NO KEY UPDATE;

-- name: GroupsOfReplicas :many
SELECT r.id AS replica_id, g.id AS group_id, g.state AS group_state
FROM replicas r
JOIN replica_groups g ON g.id = r.replica_group_id
JOIN deployments d ON d.id = g.deployment_id
WHERE r.id = ANY(@ids::uuid[]) AND g.state IN ('deploying', 'ready')
    AND (g.id = d.primary_replica_group_id OR g.id = d.target_replica_group_id)
ORDER BY g.id, r.id;

-- name: MoveReplicasToRunning :many
-- A replica of a revision with a health check takes traffic once it is healthy (SetReplicaTraffic).
UPDATE replicas r
SET state = 'running', state_changed_at = now(), updated_at = now(),
    traffic = CASE WHEN EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = r.revision_id AND v.health_check_port IS NOT NULL)
        THEN 'inactive' ELSE 'active' END
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'creating'
RETURNING r.id;

-- name: MoveReplicasToTerminated :many
UPDATE replicas r
SET state = 'terminated', traffic = 'inactive', state_changed_at = now(), updated_at = now()
WHERE r.id = ANY(@ids::uuid[]) AND r.state = @from_state::text
RETURNING r.id;

-- name: MoveReplicasToTerminating :many
UPDATE replicas r
SET state = 'terminating', traffic = 'inactive', state_changed_at = now(), updated_at = now()
WHERE r.id = ANY(@ids::uuid[]) AND r.state = @from_state::text
RETURNING r.id;

-- name: SessionsToTerminate :many
SELECT r.id, s.id AS session_id
FROM replicas r
JOIN sessions s ON s.replica_id = r.id
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'terminating'
    AND s.state NOT IN ('terminating', 'terminated', 'cancelled')
ORDER BY r.id;

-- name: ReplicaTerminateTargets :many
SELECT r.id
FROM replicas r
LEFT JOIN deployment_revisions v ON v.id = r.revision_id
WHERE r.state = 'terminating'
    AND EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminating', 'terminated', 'cancelled'))
    AND (
        -- The grace period counts from the write that stopped the requests to the Pod.
        EXISTS (
            SELECT 1 FROM runtime_objects o
            WHERE o.external_kind = @label_kind::text AND o.external_id = r.id::text AND o.observed_state = 'not_receiving'
                AND GREATEST(r.state_changed_at, o.observed_at) + make_interval(secs => COALESCE(v.termination_grace_period, 0)::float8) <= now()
        )
        -- A label that has failed for the give up time stops holding the replica.
        OR EXISTS (
            SELECT 1
            FROM (
                SELECT h.from_state, h.to_state, h.result, h.created_at
                FROM transition_history h
                WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'label_traffic')
                ORDER BY h.created_at DESC, h.id DESC
                LIMIT 1
            ) f
            WHERE f.result = 'failure' AND f.from_state = r.state AND f.to_state = r.state
                AND f.created_at + make_interval(secs => sqlc.arg(give_up_seconds)::float8 + COALESCE(v.termination_grace_period, 0)::float8) <= now()
        )
        OR EXISTS (
            SELECT 1 FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND h.from_state = 'creating' AND h.to_state = 'terminating'
        )
    )
    AND (sqlc.narg(ids)::uuid[] IS NULL OR r.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT r.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'replica' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'terminate_session')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: LockSessionCreateOwners :exec
-- The lock of the session creations of the owners, the same as the session create of the API server takes. The ids are locked in order.
SELECT pg_advisory_xact_lock(hashtextextended('session_create:' || x.id::text, 0))
FROM (SELECT DISTINCT unnest(@owner_ids::uuid[]) AS id ORDER BY 1) AS x;

-- name: ComponentProject :one
-- The project row is held until the end of the transaction, as the creates of the API do.
SELECT p.state
FROM projects p
WHERE p.id = @id
FOR NO KEY UPDATE;

-- name: ComponentTargetsUsable :one
-- Whether the resource group is active, the image is ready, every folder is ready and every
-- agent is in the resource group.
SELECT
    EXISTS (SELECT 1 FROM resource_groups g WHERE g.id = @resource_group_id AND g.is_active) AS resource_group,
    EXISTS (SELECT 1 FROM images i WHERE i.id = @image_id AND i.state = 'ready') AS image,
    (SELECT count(*) FROM vfolders v WHERE v.id = ANY(@folder_ids::uuid[]) AND v.state = 'ready') = cardinality(@folder_ids::uuid[]) AS folders,
    (SELECT count(*) FROM agents a WHERE a.id = ANY(@agent_ids::uuid[]) AND a.resource_group_id = @resource_group_id) = cardinality(@agent_ids::uuid[]) AS agents;

-- name: InsertComponentDeployment :exec
INSERT INTO deployments (id, name, domain_id, project_id, resource_group_id, creator_id, owner_id, tags, desired_state, state,
    state_changed_at, replica_count, strategy, strategy_settings, revision_history_limit, updated_at,
    managed_by)
VALUES (@id, @name, @domain_id, @project_id, @resource_group_id, @creator_id, @owner_id, @tags::varchar[], 'ready', 'pending',
    now(), @replica_count, @strategy, @strategy_settings::jsonb, @revision_history_limit, now(),
    sqlc.narg(managed_by));

-- name: InsertComponentSessionGroup :one
INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
VALUES (@project_id, @owner_id, 'spread', 'preferred')
RETURNING id;

-- name: InsertComponentReplicaGroup :one
INSERT INTO replica_groups (deployment_id, desired_current_replica_count, desired_target_replica_count, traffic_weight,
    session_group_id, state, state_changed_at)
VALUES (@deployment_id, 0, 0, 100, @session_group_id, 'ready', now())
RETURNING id;

-- name: InsertComponentRevision :one
INSERT INTO deployment_revisions (deployment_id, revision_number, image_id, resource_group_id, cluster_mode, cluster_size,
    resource_opts, environ, startup_command, bootstrap_script, callback_url,
    termination_grace_period, health_check_port, health_check_path, health_check_interval,
    health_check_max_retries, health_check_initial_delay, health_check_max_wait_time, health_check_expected_status_code,
    metrics_port, metrics_path, device_model_id, cuda_devices)
VALUES (@deployment_id, 1, @image_id, @resource_group_id, @cluster_mode, @cluster_size,
    @resource_opts::jsonb, @environ::jsonb, @startup_command, @bootstrap_script, @callback_url, @termination_grace_period,
    sqlc.narg(health_check_port), sqlc.narg(health_check_path), sqlc.narg(health_check_interval),
    sqlc.narg(health_check_max_retries), sqlc.narg(health_check_initial_delay), sqlc.narg(health_check_max_wait_time),
    sqlc.narg(health_check_expected_status_code), sqlc.narg(metrics_port), sqlc.narg(metrics_path), sqlc.narg(device_model_id),
    @cuda_devices)
RETURNING id;

-- name: InsertComponentRevisionSlot :exec
INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
VALUES (@revision_id, @resource_slot_type_id, @quantity::numeric);

-- name: InsertComponentRevisionMount :exec
INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
VALUES (@revision_id, @vfolder_id, @mount_destination, @mount_permission, @subpath);

-- name: InsertComponentRevisionPort :exec
INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
VALUES (@revision_id, @position, @port, @protocol);

-- name: SetComponentGroupAndRevision :exec
UPDATE deployments
SET primary_replica_group_id = @primary_replica_group_id, target_revision_id = @target_revision_id, updated_at = now()
WHERE id = @id;

-- name: InsertComponentAgent :exec
INSERT INTO agent_deployment_relations (deployment_id, agent_id)
VALUES (@deployment_id, @agent_id)
ON CONFLICT DO NOTHING;

-- name: InsertComponentModelDeployment :exec
INSERT INTO model_deployments (id) VALUES (@id);

-- name: InsertComponentModelRevision :one
INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, image_id, cluster_mode, cluster_size,
    resource_opts, environ, model_vfolder_id, model_mount_destination, model_mount_subpath, model_mount_permission,
    runtime_variant_id, model_definition_path, model_definition_override, revision_preset_id, device_model_id, cuda_devices)
VALUES (@model_deployment_id, 1, @deployment_revision_id, @image_id, @cluster_mode, @cluster_size,
    @resource_opts::jsonb, @environ::jsonb, @model_vfolder_id, @model_mount_destination, @model_mount_subpath,
    @model_mount_permission, @runtime_variant_id, @model_definition_path, sqlc.narg(model_definition_override)::jsonb,
    @revision_preset_id, sqlc.narg(device_model_id), @cuda_devices)
RETURNING id;

-- name: InsertComponentModelRevisionSlot :exec
INSERT INTO model_revision_resource_slots (model_revision_id, resource_slot_type_id, quantity)
VALUES (@revision_id, @resource_slot_type_id, @quantity::numeric);

-- name: InsertComponentModelRevisionMount :exec
INSERT INTO model_revision_mounts (model_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
VALUES (@revision_id, @vfolder_id, @mount_destination, @mount_permission, @subpath);

-- name: InsertComponentModelRevisionPresetValue :exec
INSERT INTO model_revision_preset_values (model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
VALUES (@revision_id, @runtime_variant_preset_id, @preset_target, @value_type, @key, @value);

-- name: TerminateComponentDeployment :execrows
UPDATE deployments
SET desired_state = 'terminated', updated_at = now()
WHERE id = @id AND desired_state <> 'terminated';

-- name: AddressCandidates :many
-- The deployments of the state with a pending ingress frontend to write: one not tried since it
-- became pending (it has no reason; whatever pends a frontend clears it), one whose cluster could
-- not be asked (the backoff decides) or one last tried the recheck time ago, by the clock of the
-- database. One not tried comes first, then the one tried longest ago.
SELECT d.id
FROM deployments d
JOIN ingress_backends b ON b.entity_type = 'deployment' AND b.entity_id = d.id
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
    AND (f.failure_reason IS NULL OR f.failure_reason = @unreached_reason::text
        OR f.updated_at <= now() - make_interval(secs => @recheck_secs::float8))
WHERE d.state = @from_state::text
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT d.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'deployment' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'write_address')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
GROUP BY d.id
ORDER BY bool_or(f.failure_reason IS NULL) DESC, min(f.updated_at), d.id
LIMIT @lim;

-- name: PendingAddressFrontends :many
-- The pending frontends of the deployment that are due, by the rule of AddressCandidates.
SELECT f.id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
WHERE b.entity_type = 'deployment' AND b.entity_id = @deployment_id::uuid AND f.state = 'pending'
    AND (f.failure_reason IS NULL OR f.failure_reason = @unreached_reason::text
        OR f.updated_at <= now() - make_interval(secs => @recheck_secs::float8))
ORDER BY f.id;

-- name: AddressTarget :many
-- What one frontend is written from. has_ingress_gateway is false when the cluster of the deployment has
-- no ingress gateway of the group. ext_authz_applied is whether the Gateway the ingress gateway has now has its
-- settings applied. The previous_ columns are the same of the previous address. previous_subdomain
-- is empty with none and with one that was never applied: the url is written by an applied record
-- alone, so a frontend with none has had no address open.
SELECT f.state, f.subdomain, f.port, b.id AS backend_id, b.entity_id AS deployment_id,
    (g.purpose = 'authenticated')::boolean AS authenticated, COALESCE(g.wildcard_domain, '')::text AS domain,
    rg.execution_environment_id, (i.id IS NOT NULL)::boolean AS has_ingress_gateway,
    COALESCE(i.gateway_namespace, '')::text AS gateway_namespace, COALESCE(i.gateway_name, '')::text AS gateway_name,
    EXISTS (
        SELECT 1 FROM ingress_gateway_auths a
        WHERE a.execution_environment_id = i.execution_environment_id AND a.gateway_namespace = i.gateway_namespace
            AND a.gateway_name = i.gateway_name AND a.ingress_gateway_id = i.id AND a.state = 'applied' AND a.unused_since IS NULL
    )::boolean AS ext_authz_applied,
    (CASE WHEN f.url IS NULL THEN '' ELSE COALESCE(f.previous_subdomain, '') END)::text AS previous_subdomain, COALESCE(f.previous_port, 0)::integer AS previous_port,
    COALESCE(pg.purpose = 'authenticated', false)::boolean AS previous_authenticated,
    COALESCE(pg.wildcard_domain, '')::text AS previous_domain, (pi.id IS NOT NULL)::boolean AS previous_has_ingress_gateway,
    COALESCE(pi.gateway_namespace, '')::text AS previous_gateway_namespace,
    COALESCE(pi.gateway_name, '')::text AS previous_gateway_name,
    EXISTS (
        SELECT 1 FROM ingress_gateway_auths a
        WHERE a.execution_environment_id = pi.execution_environment_id AND a.gateway_namespace = pi.gateway_namespace
            AND a.gateway_name = pi.gateway_name AND a.ingress_gateway_id = pi.id AND a.state = 'applied' AND a.unused_since IS NULL
    )::boolean AS previous_ext_authz_applied
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id AND b.entity_type = 'deployment'
JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
JOIN deployments d ON d.id = b.entity_id
JOIN resource_groups rg ON rg.id = d.resource_group_id
LEFT JOIN ingress_gateways i ON i.ingress_gateway_group_id = f.ingress_gateway_group_id
    AND i.execution_environment_id = rg.execution_environment_id AND i.kind = 'kubernetes'
LEFT JOIN ingress_gateway_groups pg ON pg.id = f.previous_ingress_gateway_group_id
LEFT JOIN ingress_gateways pi ON pi.ingress_gateway_group_id = f.previous_ingress_gateway_group_id
    AND pi.execution_environment_id = rg.execution_environment_id AND pi.kind = 'kubernetes'
WHERE f.id = @id AND f.state <> 'releasing';

-- name: AddressBackends :many
SELECT id, port
FROM ingress_backends
WHERE entity_type = 'deployment' AND entity_id = @deployment_id::uuid
ORDER BY id;

-- name: AddressGroups :many
-- The replica groups that take a share of the requests, and whether each has a replica to
-- receive them.
SELECT g.id, g.traffic_weight,
    EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active')::boolean AS receiving
FROM replica_groups g
WHERE g.deployment_id = @deployment_id::uuid AND g.state IN ('deploying', 'ready')
ORDER BY g.id;

-- name: LockAddressDeployment :exec
SELECT d.id
FROM deployments d
WHERE d.id = @id
FOR NO KEY UPDATE;

-- name: LockAddressFrontends :exec
SELECT f.id
FROM ingress_frontends f
WHERE f.id = ANY(@ids::uuid[])
ORDER BY f.id
FOR NO KEY UPDATE;

-- name: SetFrontendAddress :exec
-- An empty url keeps the one the frontend has. changed_at moves with the state.
UPDATE ingress_frontends
SET state = @state::text, failure_reason = NULLIF(@failure_reason::text, ''),
    url = COALESCE(NULLIF(@url::text, ''), url),
    changed_at = CASE WHEN state = @state::text THEN changed_at ELSE now() END, updated_at = now()
WHERE id = @id;

-- name: RecordTrafficApplied :exec
-- Records once, for the present ratio of the deployment, the first time no ingress frontend
-- waits to apply. With no frontend at the write of the ratio it is the time of that write. The
-- caller holds the lock of the deployment, which every writer of a ratio takes.
UPDATE deployments d
SET traffic_applied_at = CASE
    WHEN EXISTS (
        SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'deployment' AND b.entity_id = d.id AND f.created_at <= w.at)
    THEN clock_timestamp() ELSE w.at END
FROM (SELECT max(g.traffic_weight_changed_at)::timestamptz AS at FROM replica_groups g WHERE g.deployment_id = @id::uuid) w
WHERE d.id = @id::uuid AND w.at IS NOT NULL AND (d.traffic_applied_at IS NULL OR d.traffic_applied_at < w.at)
    AND NOT EXISTS (
        SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
        WHERE b.entity_type = 'deployment' AND b.entity_id = d.id);

-- name: HasPendingFrontends :one
SELECT EXISTS (
    SELECT 1
    FROM ingress_backends b
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
    WHERE b.entity_type = 'deployment' AND b.entity_id = @deployment_id::uuid
);

-- name: HasUntriedAddresses :one
-- Whether a deployment of the state has a frontend not tried since it became pending.
SELECT EXISTS (
    SELECT 1
    FROM deployments d
    JOIN ingress_backends b ON b.entity_type = 'deployment' AND b.entity_id = d.id
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending' AND f.failure_reason IS NULL
    WHERE d.state = @from_state::text
);
