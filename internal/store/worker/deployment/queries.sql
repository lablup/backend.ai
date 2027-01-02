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
    -- The time a target revision waits for its content is not counted; the completion restarts
    -- the timeout. A revision that cannot be completed times out, as a model without ports does.
    AND NOT EXISTS (
        SELECT 1
        FROM deployment_revisions v
        WHERE v.id = d.target_revision_id AND NOT v.content_complete
            AND NOT EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL
                AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))
            AND NOT EXISTS (SELECT 1 FROM transition_history f
                WHERE f.target_id = d.id AND f.target_type = 'deployment' AND f.result = 'failure'
                AND f.phase = 'complete_content:' || v.id::text)
    )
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
    desired_current_replica_count = 0, desired_target_replica_count = 0, traffic_weight = 0, approved_replica_count = 0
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
SET state = 'terminated', traffic = 'inactive', 
    -- A replica of a session keeps what it has.
    terminated_at = CASE WHEN r.runtime_id IS NOT NULL THEN GREATEST(now(), r.last_observed_at) ELSE r.terminated_at END, state_changed_at = now(), updated_at = now()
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
    -- or from the last change of the state of a frontend that is not pending, a release
    -- included. A pending one left is not waited for, and each pend of it changes its state time.
    SELECT (CASE
        WHEN tg.traffic_weight_changed_at IS NULL THEN tg.state_changed_at
        WHEN d.traffic_applied_at >= tg.traffic_weight_changed_at THEN d.traffic_applied_at
        ELSE GREATEST(tg.traffic_weight_changed_at, (
            SELECT max(f.changed_at) FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
            WHERE b.entity_type = 'deployment' AND b.entity_id = d.id AND f.state <> 'pending'))
    END)::timestamptz AS at
) since
WHERE d.state = 'deploying' AND d.desired_state = 'ready' AND tg.state = 'ready'
    AND (tg.traffic_weight = 100
        -- The ratio does not move on while an ingress frontend waits to apply. One never
        -- applied, whose write past the recheck time still says it cannot open, is not waited for.
        OR (NOT EXISTS (
                SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
                WHERE b.entity_type = 'deployment' AND b.entity_id = d.id
                    AND (f.url IS NOT NULL OR f.failure_reason IS NULL
                        OR f.failure_reason NOT IN (@no_ext_authz_reason::text, @no_route_status_reason::text)
                        OR f.updated_at < f.changed_at + make_interval(secs => @recheck_secs::float8)))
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
-- The time is that of this statement, after the lock of the deployment: the start of the
-- transaction is older than a time the ratio before was recorded applied while this one waited.
UPDATE replica_groups
SET traffic_weight = @weight::int, traffic_weight_changed_at = clock_timestamp(), updated_at = now()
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
        -- A marked group takes only the condition that reads what its environment runs.
        (g.target_revision_id IS NOT NULL AND g.desired_target_replica_count = COALESCE(d.desired_replica_count, d.replica_count) AND g.desired_current_replica_count = 0
            AND NOT EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = g.id::text)
            AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.target_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) = 0)
        OR (g.target_revision_id IS NULL AND g.desired_current_replica_count = COALESCE(d.desired_replica_count, d.replica_count)
            AND NOT EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = g.id::text)
            AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) = COALESCE(d.desired_replica_count, d.replica_count) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id) = COALESCE(d.desired_replica_count, d.replica_count))
        -- The environment makes and replaces the replicas of a marked group. Its first deployment
        -- and a replacement end once the environment accepted the last target, the wanted number
        -- of its replicas serve and none of another revision runs. Without the first, replicas of
        -- an earlier apply would end it. An apply whose result is not recorded, or a deletion
        -- asked, leaves the first unknown.
        OR (EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = g.id::text
                AND m.observed->'applied'->>'target' = COALESCE(g.target_revision_id, g.current_revision_id)::text
                AND CAST(m.observed->>'applying_at' AS timestamptz) <= CAST(m.observed->'applied'->>'at' AS timestamptz)
                AND m.observed->>'delete_requested_at' IS NULL)
            AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = COALESCE(g.target_revision_id, g.current_revision_id)) >= COALESCE(d.desired_replica_count, d.replica_count)
            AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.state IN ('creating', 'running') AND r.revision_id IS DISTINCT FROM COALESCE(g.target_revision_id, g.current_revision_id))
            -- And no replica of a session is left, a terminating one included.
            AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state <> 'terminated'))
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
        -- apply the ratio that took its requests, by the rule of TrafficTargets.
        OR (g.id IS DISTINCT FROM d.primary_replica_group_id AND g.id IS DISTINCT FROM d.target_replica_group_id
            AND NOT EXISTS (
                SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
                WHERE b.entity_type = 'deployment' AND b.entity_id = d.id
                    AND (f.url IS NOT NULL OR f.failure_reason IS NULL
                        OR f.failure_reason NOT IN (@no_ext_authz_reason::text, @no_route_status_reason::text)
                        OR f.updated_at < f.changed_at + make_interval(secs => @recheck_secs::float8)))))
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
    -- A marked group ends once its environment has deleted it.
    AND NOT EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = 'replica_group_runtime' AND m.external_id = g.id::text)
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
SET state = 'terminating', desired_current_replica_count = 0, desired_target_replica_count = 0, traffic_weight = 0, approved_replica_count = 0,
    state_changed_at = now(), updated_at = now()
WHERE g.id = ANY(@ids::uuid[]) AND g.state = @from_state::text
RETURNING g.id;

-- name: MoveGroupsToTerminated :many
UPDATE replica_groups g
SET state = 'terminated', current_revision_id = NULL, target_revision_id = NULL, approved_replica_count = 0,
    state_changed_at = now(), updated_at = now()
WHERE g.id = ANY(@ids::uuid[]) AND g.state = 'terminating'
RETURNING g.id, g.session_group_id;

-- name: GroupStepTargets :many
-- It counts the replicas of sessions alone: those an environment made after an apply with no
-- answer are not steps of the sessions.
SELECT g.id, (g.current_revision_id IS NOT NULL)::bool AS has_current, g.desired_current_replica_count, g.desired_target_replica_count,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas, d.strategy, d.strategy_settings,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)::int AS live_current
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.state = 'deploying' AND g.target_revision_id IS NOT NULL
    AND NOT (g.desired_current_replica_count = 0 AND g.desired_target_replica_count = COALESCE(d.desired_replica_count, d.replica_count))
    -- A lost replica of the current revision is not made again: the step counts it as gone.
    AND g.desired_current_replica_count >= (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)
    AND g.desired_target_replica_count = (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)
    AND g.desired_target_replica_count = (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.target_revision_id)
    AND d.state IN ('deploying')
    -- A group an environment runs makes no session: a marked one, unless it ran as sessions
    -- and its environment has not accepted it yet, and one with no replica of a session left in
    -- an environment that places its replicas. One that ran as sessions stays with them after an
    -- apply that failed.
    AND NOT EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = @group_kind::text AND m.external_id = g.id::text
        AND (m.observed->'applied' IS NOT NULL
            OR NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL)))
    -- Nor does a group with no replica of a session recorded whose environment has no runtime.
    AND NOT (
        EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = d.resource_group_id AND rg.execution_environment_id IS NOT NULL AND rg.execution_environment_id <> ALL(@built::uuid[]))
        AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL))
    AND NOT (
        EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = d.resource_group_id AND rg.execution_environment_id = ANY(@environments::uuid[]))
        AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state <> 'terminated')
        AND (NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL)
            OR NOT COALESCE((
                SELECT h.result = 'failure' FROM transition_history h
                WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'apply')
                ORDER BY h.created_at DESC, h.id DESC
                LIMIT 1), false))
    )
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
    AND g.session_group_id IS NOT NULL
    -- A group an environment runs makes no session: a marked one, unless it ran as sessions
    -- and its environment has not accepted it yet, and one with no replica of a session left in
    -- an environment that places its replicas. One that ran as sessions stays with them after an
    -- apply that failed.
    AND NOT EXISTS (SELECT 1 FROM runtime_objects m WHERE m.external_kind = @group_kind::text AND m.external_id = g.id::text
        AND (m.observed->'applied' IS NOT NULL
            OR NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL)))
    -- Nor does a group with no replica of a session recorded whose environment has no runtime.
    AND NOT (
        EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = d.resource_group_id AND rg.execution_environment_id IS NOT NULL AND rg.execution_environment_id <> ALL(@built::uuid[]))
        AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL))
    AND NOT (
        EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = d.resource_group_id AND rg.execution_environment_id = ANY(@environments::uuid[]))
        AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state <> 'terminated')
        AND (NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL)
            OR NOT COALESCE((
                SELECT h.result = 'failure' FROM transition_history h
                WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'apply')
                ORDER BY h.created_at DESC, h.id DESC
                LIMIT 1), false))
    )
    AND (g.id = d.primary_replica_group_id OR g.id = d.target_replica_group_id)
    AND (
        ((g.state = 'ready' OR g.target_revision_id IS NULL) AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) <>
            CASE WHEN EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = g.current_revision_id AND (NOT v.content_complete OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))))
                THEN LEAST(g.desired_current_replica_count, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)) ELSE g.desired_current_replica_count END)
        -- While the target revision is unfilled the replicas of the current one stay.
        OR (g.state = 'deploying' AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id) >
            GREATEST(g.desired_current_replica_count,
                CASE WHEN EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = g.target_revision_id AND (NOT v.content_complete OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))))
                    THEN LEAST((SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id), COALESCE(d.desired_replica_count, d.replica_count)) ELSE 0 END))
        OR (g.target_revision_id IS NOT NULL AND (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id) <>
            CASE WHEN EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = g.target_revision_id AND (NOT v.content_complete OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))))
                THEN LEAST(g.desired_target_replica_count, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)) ELSE g.desired_target_replica_count END)
        -- A replica that did not declare the ports of its revision is replaced.
        OR (g.target_revision_id IS NULL AND EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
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
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id)::int AS serving_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
        AND EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.revision_id))::int AS undeclared_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state = 'running' AND r.traffic = 'active' AND r.revision_id = g.current_revision_id AND NOT r.ports_declared
        AND EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.revision_id))::int AS undeclared_serving_current,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.current_revision_id)::int AS live_current, (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running') AND r.revision_id = g.target_revision_id)::int AS live_target,
    -- A revision gets no replica until its content is complete, and a model revision also has its ports.
    EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = g.current_revision_id AND (NOT v.content_complete OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id)))) AS current_unfilled,
    EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = g.target_revision_id AND (NOT v.content_complete OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id)))) AS target_unfilled,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.id = ANY(@ids::uuid[]) AND g.state = @from_state::text AND d.desired_state = 'ready'
ORDER BY g.id;

-- name: ScaleVictims :many
SELECT r.id, r.state
FROM replicas r
WHERE r.replica_group_id = @group_id AND r.state IN ('creating', 'running') AND r.runtime_id IS NULL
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
    WHERE r.id = ANY(@ids::uuid[]) AND r.state IN ('creating', 'running') AND r.runtime_id IS NULL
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
    v.callback_url, v.device_model_id, v.cuda_devices, v.container_uid, v.container_main_gid,
    v.supplementary_gids, v.use_sudo, v.interpolation_delimiters, v.image_command, v.image_service_ports,
    v.metrics_port, v.metrics_path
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
WHERE r.state = 'creating' AND r.runtime_id IS NULL AND EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state = 'running')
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
WHERE r.state = 'creating' AND r.runtime_id IS NULL AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminated', 'cancelled'))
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
WHERE r.state IN ('creating', 'running') AND r.runtime_id IS NULL AND r.state = @from_state::text AND (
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
WHERE r.state = 'terminating' AND r.runtime_id IS NULL AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state NOT IN ('terminated', 'cancelled'))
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
WHERE r.state = 'running' AND r.runtime_id IS NULL AND v.health_check_port IS NOT NULL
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
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'running' AND r.runtime_id IS NULL;

-- name: ReplicaLabelCandidates :many
-- The replicas of the state with a live session whose Pod is not recorded to have the label of
-- their traffic. The values are deployment.TrafficLabelReceiving and TrafficLabelNotReceiving.
SELECT r.id
FROM replicas r
LEFT JOIN runtime_objects o ON o.external_kind = @label_kind::text AND o.external_id = r.id::text
WHERE r.state IN ('running', 'terminating') AND r.state = @from_state::text AND r.runtime_id IS NULL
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
WHERE r.id = @id AND r.state = @from_state::text AND r.runtime_id IS NULL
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
JOIN replicas r ON r.id = o.target_id AND r.state = 'running' AND r.runtime_id IS NULL
WHERE o.external_kind = @health_kind::text AND o.target_type = 'replica' AND o.target_id = ANY(@ids::uuid[]);

-- name: SetReplicaTraffic :many
-- The running replicas of ids take traffic when they are in healthy_ids, and do not otherwise.
-- Returns the ones it changed.
UPDATE replicas r
SET traffic = CASE WHEN r.id = ANY(@healthy_ids::uuid[]) THEN 'active' ELSE 'inactive' END, updated_at = now()
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'running' AND r.runtime_id IS NULL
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
SET state = 'terminated', traffic = 'inactive', 
    -- A replica of a session keeps what it has.
    terminated_at = CASE WHEN r.runtime_id IS NOT NULL THEN GREATEST(now(), r.last_observed_at) ELSE r.terminated_at END, state_changed_at = now(), updated_at = now()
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
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'terminating' AND r.runtime_id IS NULL
    AND s.state NOT IN ('terminating', 'terminated', 'cancelled')
ORDER BY r.id;

-- name: ReplicaTerminateTargets :many
SELECT r.id
FROM replicas r
LEFT JOIN deployment_revisions v ON v.id = r.revision_id
WHERE r.state = 'terminating' AND r.runtime_id IS NULL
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
    metrics_port, metrics_path, device_model_id, cuda_devices, content_complete, container_uid, container_main_gid,
    supplementary_gids, use_sudo, interpolation_delimiters, image_command, image_service_ports)
VALUES (@deployment_id, 1, @image_id, @resource_group_id, @cluster_mode, @cluster_size,
    @resource_opts::jsonb, @environ::jsonb, @startup_command, @bootstrap_script, @callback_url, @termination_grace_period,
    sqlc.narg(health_check_port), sqlc.narg(health_check_path), sqlc.narg(health_check_interval),
    sqlc.narg(health_check_max_retries), sqlc.narg(health_check_initial_delay), sqlc.narg(health_check_max_wait_time),
    sqlc.narg(health_check_expected_status_code), sqlc.narg(metrics_port), sqlc.narg(metrics_path), sqlc.narg(device_model_id),
    @cuda_devices, @content_complete, sqlc.narg(container_uid), sqlc.narg(container_main_gid), @supplementary_gids::integer[],
    @use_sudo, sqlc.narg(interpolation_delimiters), sqlc.narg(image_command)::text[], @image_service_ports)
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

-- name: HasWaitedFrontends :one
-- Whether a rollout of the deployment waits for a pending frontend, by the rule of
-- TrafficTargets.
SELECT EXISTS (
    SELECT 1
    FROM ingress_backends b
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
    WHERE b.entity_type = 'deployment' AND b.entity_id = @deployment_id::uuid
        AND (f.url IS NOT NULL OR f.failure_reason IS NULL
            OR f.failure_reason NOT IN (@no_ext_authz_reason::text, @no_route_status_reason::text)
            OR f.updated_at < f.changed_at + make_interval(secs => @recheck_secs::float8))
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

-- name: EnvironmentGroups :many
-- The replica groups of a state that an environment runs or takes over: the marked ones, and
-- those of an environment that places its replicas with no replica of a session left or ready, and
-- those of an environment with no runtime with no replica of a session recorded. A revision of the group whose
-- content is not complete, or whose ports are not filled, waits. A failure within its backoff
-- delays the group. deferred is set when what the group asks is not judged again yet.
SELECT g.id, g.deployment_id, g.current_revision_id, g.target_revision_id, g.desired_current_replica_count,
    g.desired_target_replica_count, g.session_group_id, (g.id = d.primary_replica_group_id)::boolean AS is_primary,
    (d.target_replica_group_id IS NOT NULL)::boolean AS has_target_group,
    d.domain_id, d.project_id, d.owner_id, d.resource_group_id, d.agent_selection_policy, d.strategy, d.strategy_settings,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas,
    COALESCE(rg.execution_environment_id, '00000000-0000-0000-0000-000000000000')::uuid AS environment_id,
    o.observed, g.approved_replica_count,
    EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NOT NULL AND r.state IN ('creating', 'running')
        AND r.revision_id IS DISTINCT FROM COALESCE(g.target_revision_id, g.current_revision_id))::boolean AS others,
    EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NOT NULL AND r.state IN ('creating', 'running')
        AND r.revision_id::text <> o.observed->'applied'->>'target')::boolean AS others_applied,
    -- A new access token has a new id; the address is its URL. The hash alone leaves the query.
    COALESCE((SELECT md5(string_agg(concat_ws(':', e.id, e.access_token_id, f.id, f.url), ',' ORDER BY e.id, f.id))
        FROM deployment_group_components c
        JOIN deployment_group_dependencies e ON e.component_id = c.id
        LEFT JOIN ingress_access_tokens a ON a.id = e.access_token_id
        LEFT JOIN ingress_frontends f ON f.ingress_id = a.ingress_id AND f.state <> 'releasing'
        WHERE c.deployment_id = g.deployment_id), '')::text AS dependencies,
    COALESCE(l.error_code, '')::text AS failure_code,
    -- A change after the judgement is judged at once.
    COALESCE(l.backing_off AND NOT (l.changed AND COALESCE(l.error_code, '') = ANY(@judged_codes::text[])), false)::boolean AS deferred,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state <> 'terminated')::int AS session_replicas,
    EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL) AS has_session_replicas,
    COALESCE(rg.execution_environment_id IS NOT NULL AND rg.execution_environment_id <> ALL(@built::uuid[]), false)::boolean AS environment_unbuilt,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NOT NULL AND r.state = 'running' AND r.traffic = 'active'
        AND r.revision_id::text = COALESCE(o.observed->'applied'->>'target', g.current_revision_id::text)
        AND COALESCE(o.observed->'reported', '[]'::jsonb) ? r.runtime_id)::int AS environment_ready
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
LEFT JOIN resource_groups rg ON rg.id = d.resource_group_id
LEFT JOIN runtime_objects o ON o.external_kind = @group_kind::text AND o.external_id = g.id::text
LEFT JOIN LATERAL (
    SELECT h.error_code, h.updated_at,
        (h.result = 'failure' AND h.from_state = g.state AND h.to_state = g.state
            AND h.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(h.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
        ) AS backing_off,
        -- The deployment changed, or a token or an address of what it depends on.
        (d.updated_at > h.updated_at OR EXISTS (
            SELECT 1
            FROM deployment_group_components c
            JOIN deployment_group_dependencies e ON e.component_id = c.id
            JOIN ingress_access_tokens a ON a.id = e.access_token_id
            LEFT JOIN ingress_frontends f ON f.ingress_id = a.ingress_id AND f.state <> 'releasing'
            WHERE c.deployment_id = g.deployment_id AND (a.created_at > h.updated_at OR f.updated_at > h.updated_at)
        )) AS changed
    FROM transition_history h
    WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
        AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'apply')
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
) l ON true
WHERE g.state IN ('deploying', 'ready') AND g.state = @from_state::text AND d.desired_state = 'ready'
    AND (g.id = d.primary_replica_group_id OR g.id = d.target_replica_group_id)
    -- A group that runs as sessions is taken while it is ready and replaces no revision.
    AND (o.id IS NOT NULL OR (
        rg.execution_environment_id = ANY(@environments::uuid[])
        AND (NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state <> 'terminated')
            OR (g.state = 'ready' AND d.state = 'ready' AND g.target_revision_id IS NULL AND d.target_replica_group_id IS NULL)))
        -- One of an environment with no runtime is taken to write why it does not start.
        OR (rg.execution_environment_id IS NOT NULL AND rg.execution_environment_id <> ALL(@built::uuid[])
            AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL)))
    AND COALESCE(g.target_revision_id, g.current_revision_id) IS NOT NULL
    AND NOT EXISTS (
        SELECT 1 FROM deployment_revisions v
        WHERE v.id IN (g.current_revision_id, g.target_revision_id)
            AND (NOT v.content_complete OR EXISTS (
                SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL
                    AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id)))
    )
    -- The environment of the mark, or else of the resource group.
    AND (sqlc.narg(environment)::text IS NULL
        OR COALESCE(o.observed->>'execution_environment_id', rg.execution_environment_id::text) = sqlc.narg(environment)::text)
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(after)::uuid IS NULL OR g.id > sqlc.narg(after)::uuid)
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT g.id = ANY(sqlc.narg(skip)::uuid[]))
    -- A judgement within its backoff keeps an applied group: its number can still be set.
    AND (NOT COALESCE(l.backing_off, false) OR (l.error_code = ANY(@judged_codes::text[]) AND (l.changed OR o.observed->'applied' IS NOT NULL)))
ORDER BY g.id
LIMIT @lim;

-- name: EnvironmentIDs :many
-- The execution environments, to read the groups to apply of each.
SELECT id FROM execution_environments ORDER BY id;

-- name: EndedEnvironmentGroups :many
-- The marked replica groups that ended or end, or that have no revision to run (a first
-- deployment that rolled back), whose environment may still hold them. Only those with a
-- deletion to ask now: none asked yet, or the confirmation is due.
SELECT g.id, o.observed
FROM runtime_objects o
JOIN replica_groups g ON o.target_type = 'replica_group' AND g.id = o.target_id
WHERE o.external_kind = @group_kind::text AND (g.state IN ('terminating', 'terminated')
        OR (g.state = 'ready' AND g.current_revision_id IS NULL AND g.target_revision_id IS NULL))
    AND COALESCE(GREATEST(CAST(o.observed->>'delete_requested_at' AS timestamptz), CAST(o.observed->>'applying_at' AS timestamptz))
        <= sqlc.arg(due_before)::timestamptz OR o.observed->>'delete_requested_at' IS NULL, TRUE)
ORDER BY o.observed_at, g.id
LIMIT @lim;

-- name: LostEnvironmentGroups :many
-- The marked groups whose execution environment is deleted: nothing can delete them there.
SELECT (o.external_id::uuid)::uuid AS id
FROM runtime_objects o
WHERE o.external_kind = @group_kind::text AND NOT EXISTS (
    SELECT 1 FROM execution_environments e WHERE e.id = (o.observed->>'execution_environment_id')::uuid)
ORDER BY 1;

-- name: LockGroup :many
SELECT g.id FROM replica_groups g WHERE g.id = @id::uuid FOR NO KEY UPDATE;

-- name: ObservableGroups :many
-- The marked replica groups an environment is asked about, in the order of their ids: those that
-- run or end, and the ended ones with a replica that has not ended.
SELECT g.id, g.deployment_id, (m.observed->>'execution_environment_id')::uuid AS environment_id, clock_timestamp()::timestamptz AS at
FROM replica_groups g
JOIN runtime_objects m ON m.target_type = 'replica_group' AND g.id = m.target_id AND m.external_kind = @group_kind::text
WHERE (g.state IN ('deploying', 'ready', 'terminating')
        OR EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.state <> 'terminated' AND r.runtime_id IS NOT NULL))
    AND (sqlc.narg(after)::uuid IS NULL OR g.id > sqlc.narg(after)::uuid)
ORDER BY g.id
LIMIT @lim;

-- name: LockObservedGroup :one
-- The group an observation is recorded for, held until the commit as every writer of its
-- replicas holds it first.
SELECT g.deployment_id, g.state, d.state AS deployment_state
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.id = @id
FOR NO KEY UPDATE OF g;

-- name: ObservedReplica :one
-- A replica of the group by the id its environment has for it. The columns are those of
-- RuntimeReplicas.
SELECT r.runtime_id::text AS runtime_id, r.id, r.state, r.traffic, r.agent_id, r.reason, r.started_at, r.updated_at,
    EXISTS (SELECT 1 FROM resource_allocations a WHERE a.replica_id = r.id) AS allocated,
    COALESCE((SELECT o.observed_state FROM runtime_objects o
        WHERE o.external_kind = 'health_check' AND o.external_id = r.id::text), '')::text AS health,
    EXISTS (SELECT 1 FROM deployment_revisions v
        WHERE v.id = r.revision_id AND v.health_check_port IS NOT NULL) AS has_health_check
FROM replicas r
WHERE r.replica_group_id = @group_id AND r.runtime_id = @runtime_id::text
FOR NO KEY UPDATE OF r;

-- name: RuntimeReplicas :many
-- The replicas of the group that an environment reported and that have not ended, and the ended
-- ones of reported, read with no lock to find the ones a report changes.
SELECT r.runtime_id::text AS runtime_id, r.id, r.state, r.traffic, r.agent_id, r.reason, r.started_at, r.updated_at,
    EXISTS (SELECT 1 FROM resource_allocations a WHERE a.replica_id = r.id) AS allocated,
    COALESCE((SELECT o.observed_state FROM runtime_objects o
        WHERE o.external_kind = 'health_check' AND o.external_id = r.id::text), '')::text AS health,
    EXISTS (SELECT 1 FROM deployment_revisions v
        WHERE v.id = r.revision_id AND v.health_check_port IS NOT NULL) AS has_health_check
FROM replicas r
WHERE r.replica_group_id = @group_id AND r.runtime_id IS NOT NULL
    AND (r.state <> 'terminated' OR r.runtime_id = ANY(@reported::text[]))
ORDER BY r.id;

-- name: ObservedRevision :one
-- The revision of the deployment, whether it asks for a GPU and whether it has a health check;
-- no row for a revision of another deployment.
SELECT (v.cuda_devices > 0 OR EXISTS (
        SELECT 1 FROM deployment_revision_resource_slots s
        JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
        WHERE s.deployment_revision_id = v.id AND t.slot_name = 'cuda.mem' AND s.quantity > 0))::boolean AS wants_gpu,
    (v.health_check_port IS NOT NULL)::boolean AS has_health_check
FROM deployment_revisions v
WHERE v.id = @revision_id AND v.deployment_id = @deployment_id;

-- name: ObservedRevisionSlots :many
SELECT t.slot_name, s.quantity::text AS quantity
FROM deployment_revision_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.deployment_revision_id = @revision_id
ORDER BY t.slot_name;

-- name: AgentOfEnvironment :one
SELECT EXISTS (SELECT 1 FROM agents a WHERE a.id = @agent_id::uuid AND a.execution_environment_id = @environment_id::uuid)::boolean AS found;

-- name: ObservedDevice :one
SELECT d.id, d.memory::bigint::text AS memory
FROM agent_devices d
WHERE d.agent_id = @agent_id::uuid AND d.driver = @driver::text AND d.pool = @pool::text
    AND d.device_name = @device_name::text AND d.gone_at IS NULL;

-- name: InsertObservedReplica :one
INSERT INTO replicas (deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic, ports_declared,
    runtime_id, agent_id, reason, started_at, terminated_at)
VALUES (@deployment_id, @replica_group_id, @revision_id::uuid, @state::text, now(), @traffic::text,
    EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = @revision_id::uuid),
    @runtime_id::text, sqlc.narg(agent_id)::uuid, sqlc.narg(reason)::text, sqlc.narg(started_at)::timestamptz,
    CASE WHEN @state::text = 'terminated' THEN sqlc.narg(ended_at)::timestamptz END)
RETURNING id;

-- name: UpdateObservedReplica :exec
-- The agent and the start of a replica stay once known. The end is not before the time up to
-- which its usage is recorded.
UPDATE replicas r
SET state = @state::text, traffic = @traffic::text,
    state_changed_at = CASE WHEN r.state <> @state::text THEN now() ELSE r.state_changed_at END,
    agent_id = COALESCE(r.agent_id, sqlc.narg(agent_id)::uuid), reason = sqlc.narg(reason)::text,
    started_at = COALESCE(r.started_at, sqlc.narg(started_at)::timestamptz),
    terminated_at = CASE WHEN @state::text = 'terminated' THEN GREATEST(sqlc.narg(ended_at)::timestamptz, r.last_observed_at) END,
    updated_at = now()
WHERE r.id = @id;

-- name: EndRuntimeReplicas :many
WITH old AS (
    SELECT r.id, r.state
    FROM replicas r
    WHERE r.replica_group_id = @group_id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
    ORDER BY r.id
    FOR NO KEY UPDATE
)
UPDATE replicas r
SET state = 'terminated', traffic = 'inactive', terminated_at = GREATEST(now(), r.last_observed_at),
    state_changed_at = now(), updated_at = now()
FROM old
WHERE r.id = old.id
RETURNING r.id, old.state AS from_state;
-- name: SetApprovedReplicas :exec
UPDATE replica_groups
SET approved_replica_count = @approved::int, updated_at = now()
WHERE id = @id AND approved_replica_count <> @approved::int;

-- name: EndedEnvironmentGroupMark :one
-- The mark of one group, while the group is still one EndedEnvironmentGroups lists.
SELECT o.observed
FROM runtime_objects o
JOIN replica_groups g ON o.target_type = 'replica_group' AND g.id = o.target_id
WHERE o.external_kind = @group_kind::text AND o.external_id = @external_id::text AND (g.state IN ('terminating', 'terminated')
        OR (g.state = 'ready' AND g.current_revision_id IS NULL AND g.target_revision_id IS NULL));

-- name: SessionReplacementTargets :many
-- The replica groups of a state whose environment accepted them and that still have a replica
-- of a session to end.
SELECT g.id, (g.id = d.primary_replica_group_id)::boolean AS is_primary,
    (d.target_replica_group_id IS NOT NULL)::boolean AS has_target_group, d.strategy,
    COALESCE(d.desired_replica_count, d.replica_count)::int AS replicas,
    g.desired_current_replica_count, g.desired_target_replica_count, g.current_revision_id, m.observed, d.strategy_settings,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NOT NULL AND r.state = 'running' AND r.traffic = 'active'
        AND r.revision_id::text = m.observed->'applied'->>'target' AND COALESCE(m.observed->'reported', '[]'::jsonb) ? r.runtime_id)::int AS ready_applied,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NOT NULL AND r.state = 'running' AND r.traffic = 'active'
        AND COALESCE(m.observed->'reported', '[]'::jsonb) ? r.runtime_id)::int AS ready,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running'))::int AS live,
    (SELECT count(*) FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state = 'running' AND r.traffic = 'active')::int AS serving
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
JOIN runtime_objects m ON m.external_kind = @group_kind::text AND m.external_id = g.id::text
WHERE g.state IN ('deploying', 'ready') AND g.state = @from_state::text AND d.desired_state = 'ready'
    AND m.observed->'applied' IS NOT NULL
    AND EXISTS (SELECT 1 FROM replicas r WHERE r.replica_group_id = g.id AND r.runtime_id IS NULL AND r.state IN ('creating', 'running'))
    AND (sqlc.narg(ids)::uuid[] IS NULL OR g.id = ANY(sqlc.narg(ids)::uuid[]))
    AND (sqlc.narg(after)::uuid IS NULL OR g.id > sqlc.narg(after)::uuid)
    AND (sqlc.narg(skip)::uuid[] IS NULL OR NOT g.id = ANY(sqlc.narg(skip)::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = g.id AND h.target_type = 'replica_group' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'replace_sessions')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = g.state AND l.to_state = g.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY g.id
LIMIT @lim;

-- name: SessionReplicaVictims :many
-- The replicas of sessions to end, those that do not serve first, the oldest first.
SELECT r.id
FROM replicas r
WHERE r.replica_group_id = @group_id AND r.state IN ('creating', 'running') AND r.runtime_id IS NULL
ORDER BY (r.state = 'running' AND r.traffic = 'active'), r.created_at, r.id
LIMIT @lim;

-- name: RecordReportedReplicas :exec
-- The replicas the last report of a marked group had as ready or unknown. reported_at is when
-- that report was asked: one asked before it is not written. A report that changes nothing is
-- written only as the first of its worker process, so that an earlier process cannot write an
-- older one after it, or as the first past a lowered number.
WITH v AS (
    SELECT to_jsonb(sqlc.arg(runtime_ids)::text[]) AS ids, sqlc.arg(asked_at)::timestamptz AS asked,
        sqlc.arg(call_seconds)::float8 * interval '1 second' AS call, sqlc.arg(observer)::text AS observer
)
UPDATE runtime_objects o
SET observed = o.observed || jsonb_build_object('reported', v.ids, 'reported_at', v.asked, 'reported_by', v.observer)
FROM v
WHERE o.external_kind = sqlc.arg(group_kind)::text AND o.external_id = sqlc.arg(group_id)::text
    AND COALESCE(v.asked > (o.observed->>'reported_at')::timestamptz, true)
    AND (o.observed->'reported' IS DISTINCT FROM v.ids
        OR o.observed->>'reported_by' IS DISTINCT FROM v.observer
        OR (v.asked > (o.observed->>'shrunk_at')::timestamptz + v.call
            AND NOT COALESCE((o.observed->>'reported_at')::timestamptz > (o.observed->>'shrunk_at')::timestamptz + v.call, false)));

-- name: LockObservationLease :one
-- The row of the lease of the observation while this holder holds it with this term and it has
-- not expired. The shared lock keeps it from being acquired by another holder until the write
-- commits.
SELECT term FROM leases
WHERE name = @name AND holder = @holder AND term = @term AND expires_at > now()
FOR SHARE;

-- name: TurnPending :many
-- The mark of the group when a report asked at asked_at is the first past its change of
-- revision: one asked more than the call timeout after turned_at, and no older than reported_at.
SELECT o.external_id
FROM runtime_objects o
WHERE o.external_kind = sqlc.arg(group_kind)::text AND o.external_id = sqlc.arg(group_id)::text
    AND sqlc.arg(asked_at)::timestamptz > (o.observed->>'turned_at')::timestamptz + sqlc.arg(call_seconds)::float8 * interval '1 second'
    AND COALESCE(sqlc.arg(asked_at)::timestamptz >= (o.observed->>'reported_at')::timestamptz, true)
    AND NOT COALESCE((o.observed->>'turn_seen_at')::timestamptz > (o.observed->>'turned_at')::timestamptz + sqlc.arg(call_seconds)::float8 * interval '1 second', false);

-- name: RecordTurnSeen :exec
-- turn_seen_at is when a report past turned_at whose replicas are all recorded was asked; it is
-- written after the replicas, as the group counts as replacing until then.
UPDATE runtime_objects o
SET observed = o.observed || jsonb_build_object('turn_seen_at', sqlc.arg(asked_at)::timestamptz)
WHERE o.external_kind = sqlc.arg(group_kind)::text AND o.external_id = sqlc.arg(group_id)::text
    AND sqlc.arg(asked_at)::timestamptz > (o.observed->>'turned_at')::timestamptz + sqlc.arg(call_seconds)::float8 * interval '1 second';
