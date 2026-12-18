-- name: CreateSchedulingProfile :one
INSERT INTO scheduling_profiles (
    name, scheduler, scheduler_settings, agent_selector, agent_selector_settings, pending_timeout_seconds,
    allow_fractional_resource_fragmentation, default_tier, default_priority, default_is_preemptible,
    default_agent_selection_policy, cuda_share_unit_memory, handler_options, deployment_default_agent_selection_policy,
    deployment_default_deploying_timeout_seconds, deployment_route_cleanup_target_statuses, preemption_enabled,
    preemption_order, preemption_mode, preemption_min_runtime_seconds, preemption_victim_scope,
    fair_share_half_life_days, fair_share_lookback_days, fair_share_default_weight
)
VALUES (
    @name,
    @scheduler,
    @scheduler_settings::jsonb,
    @agent_selector,
    @agent_selector_settings::jsonb,
    COALESCE(sqlc.narg(pending_timeout_seconds)::double precision, 0),
    COALESCE(sqlc.narg(allow_fractional_resource_fragmentation)::boolean, true),
    COALESCE(sqlc.narg(default_tier)::integer, 10),
    COALESCE(sqlc.narg(default_priority)::integer, 0),
    COALESCE(sqlc.narg(default_is_preemptible)::boolean, true),
    COALESCE(sqlc.narg(default_agent_selection_policy)::varchar, 'preferred'),
    COALESCE(sqlc.narg(cuda_share_unit_memory)::bigint, 2147483648),
    @handler_options::jsonb,
    COALESCE(sqlc.narg(deployment_default_agent_selection_policy)::varchar, 'preferred'),
    COALESCE(sqlc.narg(deployment_default_deploying_timeout_seconds)::integer, 7200),
    COALESCE(sqlc.narg(deployment_route_cleanup_target_statuses)::varchar[], ARRAY['unhealthy']::varchar[]),
    COALESCE(sqlc.narg(preemption_enabled)::boolean, false),
    COALESCE(sqlc.narg(preemption_order)::varchar, 'oldest'),
    COALESCE(sqlc.narg(preemption_mode)::varchar, 'terminate'),
    COALESCE(sqlc.narg(preemption_min_runtime_seconds)::double precision, 0),
    COALESCE(sqlc.narg(preemption_victim_scope)::varchar, 'user'),
    COALESCE(sqlc.narg(fair_share_half_life_days)::integer, 7),
    COALESCE(sqlc.narg(fair_share_lookback_days)::integer, 28),
    COALESCE(sqlc.narg(fair_share_default_weight)::text::numeric, 1)
)
RETURNING id;

-- name: GetSchedulingProfile :one
SELECT id, name, scheduler, scheduler_settings, agent_selector, agent_selector_settings, pending_timeout_seconds,
    allow_fractional_resource_fragmentation, default_tier, default_priority, default_is_preemptible,
    default_agent_selection_policy, cuda_share_unit_memory, handler_options, deployment_default_agent_selection_policy,
    deployment_default_deploying_timeout_seconds, deployment_route_cleanup_target_statuses, preemption_enabled,
    preemption_order, preemption_mode, preemption_min_runtime_seconds, preemption_victim_scope,
    fair_share_half_life_days, fair_share_lookback_days, fair_share_default_weight::text AS fair_share_default_weight, created_at, updated_at
FROM scheduling_profiles
WHERE id = @id;

-- name: LockSchedulingProfile :one
SELECT id
FROM scheduling_profiles
WHERE id = @id
FOR UPDATE;

-- name: UpdateSchedulingProfile :one
UPDATE scheduling_profiles
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    scheduler = COALESCE(sqlc.narg(scheduler)::varchar, scheduler),
    scheduler_settings = COALESCE(sqlc.narg(scheduler_settings)::jsonb, scheduler_settings),
    agent_selector = COALESCE(sqlc.narg(agent_selector)::varchar, agent_selector),
    agent_selector_settings = COALESCE(sqlc.narg(agent_selector_settings)::jsonb, agent_selector_settings),
    pending_timeout_seconds = COALESCE(sqlc.narg(pending_timeout_seconds)::double precision, pending_timeout_seconds),
    allow_fractional_resource_fragmentation = COALESCE(sqlc.narg(allow_fractional_resource_fragmentation)::boolean, allow_fractional_resource_fragmentation),
    default_tier = COALESCE(sqlc.narg(default_tier)::integer, default_tier),
    default_priority = COALESCE(sqlc.narg(default_priority)::integer, default_priority),
    default_is_preemptible = COALESCE(sqlc.narg(default_is_preemptible)::boolean, default_is_preemptible),
    default_agent_selection_policy = COALESCE(sqlc.narg(default_agent_selection_policy)::varchar, default_agent_selection_policy),
    cuda_share_unit_memory = COALESCE(sqlc.narg(cuda_share_unit_memory)::bigint, cuda_share_unit_memory),
    handler_options = COALESCE(sqlc.narg(handler_options)::jsonb, handler_options),
    deployment_default_agent_selection_policy = COALESCE(sqlc.narg(deployment_default_agent_selection_policy)::varchar, deployment_default_agent_selection_policy),
    deployment_default_deploying_timeout_seconds = COALESCE(sqlc.narg(deployment_default_deploying_timeout_seconds)::integer, deployment_default_deploying_timeout_seconds),
    deployment_route_cleanup_target_statuses = COALESCE(sqlc.narg(deployment_route_cleanup_target_statuses)::varchar[], deployment_route_cleanup_target_statuses),
    preemption_enabled = COALESCE(sqlc.narg(preemption_enabled)::boolean, preemption_enabled),
    preemption_order = COALESCE(sqlc.narg(preemption_order)::varchar, preemption_order),
    preemption_mode = COALESCE(sqlc.narg(preemption_mode)::varchar, preemption_mode),
    preemption_min_runtime_seconds = COALESCE(sqlc.narg(preemption_min_runtime_seconds)::double precision, preemption_min_runtime_seconds),
    preemption_victim_scope = COALESCE(sqlc.narg(preemption_victim_scope)::varchar, preemption_victim_scope),
    fair_share_half_life_days = COALESCE(sqlc.narg(fair_share_half_life_days)::integer, fair_share_half_life_days),
    fair_share_lookback_days = COALESCE(sqlc.narg(fair_share_lookback_days)::integer, fair_share_lookback_days),
    fair_share_default_weight = COALESCE(sqlc.narg(fair_share_default_weight)::text::numeric, fair_share_default_weight),
    updated_at = now()
WHERE id = @id
RETURNING id;

-- name: TouchSchedulingProfile :one
UPDATE scheduling_profiles
SET updated_at = now()
WHERE id = @id
RETURNING id;

-- name: DeleteSchedulingProfile :execrows
DELETE FROM scheduling_profiles
WHERE id = @id;

-- name: SchedulingProfileInUse :one
SELECT EXISTS (SELECT 1 FROM resource_groups WHERE scheduling_profile_id = @id);

-- name: SchedulingProfileIsDefault :one
SELECT is_default FROM scheduling_profiles WHERE id = @id;

-- name: ListSchedulingProfileWeights :many
SELECT w.scheduling_profile_id, t.slot_name, w.weight::text AS weight
FROM scheduling_profile_fair_share_weights w
JOIN resource_slot_types t ON t.id = w.resource_slot_type_id
WHERE w.scheduling_profile_id = ANY(@ids::uuid[])
ORDER BY w.scheduling_profile_id, t.rank, t.slot_name;

-- name: ExistingSlotNames :many
SELECT slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]);

-- name: DeleteSchedulingProfileWeights :exec
DELETE FROM scheduling_profile_fair_share_weights
WHERE scheduling_profile_id = @id;

-- name: InsertSchedulingProfileWeights :execrows
INSERT INTO scheduling_profile_fair_share_weights (scheduling_profile_id, resource_slot_type_id, weight)
SELECT @id::uuid, t.id, w.weight::numeric
FROM unnest(@slot_names::varchar[]) WITH ORDINALITY AS n(slot_name, pos)
JOIN unnest(@weights::text[]) WITH ORDINALITY AS w(weight, pos) ON w.pos = n.pos
JOIN resource_slot_types t ON t.slot_name = n.slot_name;
