-- name: ObserveRunning :many
-- The running kernels with time to observe: the slice they are in is not complete, so the
-- observation ends at @boundary, the last slice boundary. lookback_days is the lookback of the
-- profile of the resource group.
SELECT k.id AS kernel_id, k.session_id, s.user_id, s.project_id, p.domain_id, s.resource_group_id,
    k.started_at, k.last_observed_at, k.terminated_at, sp.fair_share_lookback_days AS lookback_days
FROM kernels k
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
JOIN resource_groups g ON g.id = s.resource_group_id
JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE k.started_at IS NOT NULL AND k.terminated_at IS NULL AND s.user_id IS NOT NULL
    AND (k.last_observed_at IS NULL OR k.last_observed_at < @boundary::timestamptz)
    AND COALESCE(k.last_observed_at, k.started_at) < @boundary::timestamptz
ORDER BY k.last_observed_at NULLS FIRST, k.id
LIMIT @lim
FOR UPDATE OF k SKIP LOCKED;

-- name: ObserveTerminated :many
-- The kernels that ended after their last observation, within the lookback of their resource
-- group. @since is the longest lookback of any profile before now, a bound the index on
-- terminated_at can range over; the lookback of the group narrows it.
SELECT k.id AS kernel_id, k.session_id, s.user_id, s.project_id, p.domain_id, s.resource_group_id,
    k.started_at, k.last_observed_at, k.terminated_at, sp.fair_share_lookback_days AS lookback_days
FROM kernels k
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
JOIN resource_groups g ON g.id = s.resource_group_id
JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE k.started_at IS NOT NULL AND k.terminated_at IS NOT NULL AND s.user_id IS NOT NULL
    AND k.terminated_at > COALESCE(k.last_observed_at, k.started_at)
    AND k.terminated_at >= @since::timestamptz
    AND k.terminated_at >= sqlc.arg(now)::timestamptz - sp.fair_share_lookback_days * interval '1 day'
ORDER BY k.terminated_at, k.id
LIMIT @lim
FOR UPDATE OF k SKIP LOCKED;

-- name: ObserveRunningReplicas :many
-- ObserveRunning of the replicas that run without a session; one that runs as a session is
-- recorded by its kernels. The user is the owner of the deployment, as for a replica session.
SELECT r.id AS replica_id, d.owner_id AS user_id, d.project_id, d.domain_id, d.resource_group_id,
    r.started_at, r.last_observed_at, r.terminated_at, sp.fair_share_lookback_days AS lookback_days
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
JOIN resource_groups g ON g.id = d.resource_group_id
JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE r.runtime_id IS NOT NULL AND r.state <> 'terminated' AND r.started_at IS NOT NULL AND r.terminated_at IS NULL
    AND (r.last_observed_at IS NULL OR r.last_observed_at < @boundary::timestamptz)
    AND COALESCE(r.last_observed_at, r.started_at) < @boundary::timestamptz
    -- One that waits for its allocation is left, so that it is counted from its start once it has one.
    AND EXISTS (SELECT 1 FROM resource_allocations a WHERE a.replica_id = r.id)
ORDER BY r.last_observed_at NULLS FIRST, r.id
LIMIT @lim
FOR UPDATE OF r SKIP LOCKED;

-- name: ObserveTerminatedReplicas :many
-- ObserveTerminated of the replicas that run without a session.
SELECT r.id AS replica_id, d.owner_id AS user_id, d.project_id, d.domain_id, d.resource_group_id,
    r.started_at, r.last_observed_at, r.terminated_at, sp.fair_share_lookback_days AS lookback_days
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
JOIN resource_groups g ON g.id = d.resource_group_id
JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE r.runtime_id IS NOT NULL AND r.started_at IS NOT NULL AND r.terminated_at IS NOT NULL
    AND r.terminated_at > COALESCE(r.last_observed_at, r.started_at)
    AND r.terminated_at >= @since::timestamptz
    AND r.terminated_at >= sqlc.arg(now)::timestamptz - sp.fair_share_lookback_days * interval '1 day'
ORDER BY r.terminated_at, r.id
LIMIT @lim
FOR UPDATE OF r SKIP LOCKED;

-- name: MaxLookbackDays :one
-- scheduling_profiles has a few rows and no index on fair_share_lookback_days: delete the mark when it has one.
/* @sqlc-vet-disable */
SELECT COALESCE(max(fair_share_lookback_days), 0)::int AS days FROM scheduling_profiles;

-- name: KernelAllocations :many
-- What each kernel was ever allocated: the allocations that were used.
SELECT ra.kernel_id::uuid AS kernel_id, t.slot_name, COALESCE(ra.used, 0)::float8 AS amount
FROM resource_allocations ra
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE ra.kernel_id = ANY(@kernel_ids::uuid[]) AND ra.used_at IS NOT NULL;

-- name: ReplicaAllocations :many
-- KernelAllocations of the replicas.
SELECT ra.replica_id::uuid AS replica_id, t.slot_name, COALESCE(ra.used, 0)::float8 AS amount
FROM resource_allocations ra
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE ra.replica_id = ANY(@replica_ids::uuid[]) AND ra.used_at IS NOT NULL;

-- name: InsertUsageRecords :exec
INSERT INTO kernel_usage_records (id, kernel_id, session_id, user_id, project_id, domain_id, resource_group_id, period_start, period_end)
SELECT u.id, u.kernel_id, u.session_id, u.user_id, u.project_id, u.domain_id, u.resource_group_id, u.period_start, u.period_end
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@kernel_ids::uuid[]) AS kernel_id, unnest(@session_ids::uuid[]) AS session_id, unnest(@user_ids::uuid[]) AS user_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@domain_ids::uuid[]) AS domain_id, unnest(@resource_group_ids::uuid[]) AS resource_group_id, unnest(@period_starts::timestamptz[]) AS period_start, unnest(@period_ends::timestamptz[]) AS period_end) AS u;

-- name: InsertReplicaUsageRecords :exec
INSERT INTO kernel_usage_records (id, replica_id, user_id, project_id, domain_id, resource_group_id, period_start, period_end)
SELECT u.id, u.replica_id, u.user_id, u.project_id, u.domain_id, u.resource_group_id, u.period_start, u.period_end
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@replica_ids::uuid[]) AS replica_id, unnest(@user_ids::uuid[]) AS user_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@domain_ids::uuid[]) AS domain_id, unnest(@resource_group_ids::uuid[]) AS resource_group_id, unnest(@period_starts::timestamptz[]) AS period_start, unnest(@period_ends::timestamptz[]) AS period_end) AS u;

-- name: InsertUsageRecordSlots :exec
INSERT INTO kernel_usage_record_slots (kernel_usage_record_id, resource_slot_type_id, resource_usage)
SELECT u.record_id, t.id, u.usage::numeric
FROM (SELECT unnest(@record_ids::uuid[]) AS record_id, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
JOIN resource_slot_types t ON t.slot_name = u.slot_name;

-- name: AddDomainUsage :many
-- Adds the usage to the bucket of its day, which it creates, and returns the id of each bucket it
-- touched. A new slot row has capacity 0 until the capacity of the bucket is set.
WITH delta AS (
    SELECT u.resource_group_id, u.domain_id, (u.day AT TIME ZONE 'UTC')::date AS day, u.slot_name, u.usage
    FROM (SELECT unnest(@resource_group_ids::uuid[]) AS resource_group_id, unnest(@domain_ids::uuid[]) AS domain_id, unnest(@days::timestamptz[]) AS day, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
), buckets AS (
    INSERT INTO domain_usage_buckets (resource_group_id, domain_id, period_start, period_end)
    SELECT DISTINCT d.resource_group_id, d.domain_id, d.day, d.day FROM delta d WHERE true ORDER BY d.resource_group_id, d.domain_id, d.day
    ON CONFLICT (domain_id, resource_group_id, period_start) DO UPDATE SET updated_at = now()
    RETURNING id, resource_group_id, domain_id, period_start
)
INSERT INTO domain_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, sum(d.usage)::numeric, 0
FROM delta d
JOIN buckets b ON b.resource_group_id = d.resource_group_id AND b.domain_id = d.domain_id AND b.period_start = d.day
JOIN resource_slot_types t ON t.slot_name = d.slot_name
GROUP BY b.id, t.id
ORDER BY b.id, t.id
ON CONFLICT (usage_bucket_id, resource_slot_type_id)
    DO UPDATE SET resource_usage = domain_usage_bucket_slots.resource_usage + EXCLUDED.resource_usage
    RETURNING usage_bucket_id;

-- name: AddProjectUsage :many
WITH delta AS (
    SELECT u.resource_group_id, u.domain_id, u.project_id, (u.day AT TIME ZONE 'UTC')::date AS day, u.slot_name, u.usage
    FROM (SELECT unnest(@resource_group_ids::uuid[]) AS resource_group_id, unnest(@domain_ids::uuid[]) AS domain_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@days::timestamptz[]) AS day, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
), buckets AS (
    INSERT INTO project_usage_buckets (resource_group_id, domain_id, project_id, period_start, period_end)
    SELECT DISTINCT d.resource_group_id, d.domain_id, d.project_id, d.day, d.day FROM delta d WHERE true ORDER BY d.resource_group_id, d.project_id, d.day
    ON CONFLICT (project_id, resource_group_id, period_start) DO UPDATE SET updated_at = now()
    RETURNING id, resource_group_id, project_id, period_start
)
INSERT INTO project_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, sum(d.usage)::numeric, 0
FROM delta d
JOIN buckets b ON b.resource_group_id = d.resource_group_id AND b.project_id = d.project_id AND b.period_start = d.day
JOIN resource_slot_types t ON t.slot_name = d.slot_name
GROUP BY b.id, t.id
ORDER BY b.id, t.id
ON CONFLICT (usage_bucket_id, resource_slot_type_id)
    DO UPDATE SET resource_usage = project_usage_bucket_slots.resource_usage + EXCLUDED.resource_usage
    RETURNING usage_bucket_id;

-- name: AddUserUsage :many
WITH delta AS (
    SELECT u.resource_group_id, u.domain_id, u.project_id, u.user_id, (u.day AT TIME ZONE 'UTC')::date AS day, u.slot_name, u.usage
    FROM (SELECT unnest(@resource_group_ids::uuid[]) AS resource_group_id, unnest(@domain_ids::uuid[]) AS domain_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@user_ids::uuid[]) AS user_id, unnest(@days::timestamptz[]) AS day, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
), buckets AS (
    INSERT INTO user_usage_buckets (resource_group_id, domain_id, project_id, user_id, period_start, period_end)
    SELECT DISTINCT d.resource_group_id, d.domain_id, d.project_id, d.user_id, d.day, d.day FROM delta d WHERE true ORDER BY d.resource_group_id, d.user_id, d.project_id, d.day
    ON CONFLICT (user_id, project_id, resource_group_id, period_start) DO UPDATE SET updated_at = now()
    RETURNING id, resource_group_id, project_id, user_id, period_start
)
INSERT INTO user_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, sum(d.usage)::numeric, 0
FROM delta d
JOIN buckets b ON b.resource_group_id = d.resource_group_id AND b.project_id = d.project_id AND b.user_id = d.user_id AND b.period_start = d.day
JOIN resource_slot_types t ON t.slot_name = d.slot_name
GROUP BY b.id, t.id
ORDER BY b.id, t.id
ON CONFLICT (usage_bucket_id, resource_slot_type_id)
    DO UPDATE SET resource_usage = user_usage_bucket_slots.resource_usage + EXCLUDED.resource_usage
    RETURNING usage_bucket_id;

-- name: MarkObserved :exec
UPDATE kernels k
SET last_observed_at = u.observed_at
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@observed_ats::timestamptz[]) AS observed_at) AS u
WHERE k.id = u.id;

-- name: MarkReplicasObserved :exec
UPDATE replicas r
SET last_observed_at = u.observed_at
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@observed_ats::timestamptz[]) AS observed_at) AS u
WHERE r.id = u.id;

-- name: ResourceGroups :many
SELECT g.id FROM resource_groups g ORDER BY g.id;

-- name: GroupProfile :one
SELECT sp.id AS profile_id, sp.fair_share_half_life_days, sp.fair_share_lookback_days, sp.fair_share_default_weight::float8 AS default_weight
FROM resource_groups g
JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE g.id = @resource_group_id;

-- name: ProfileSlotWeights :many
SELECT t.slot_name, w.weight::float8 AS weight
FROM scheduling_profile_fair_share_weights w
JOIN resource_slot_types t ON t.id = w.resource_slot_type_id
WHERE w.scheduling_profile_id = @profile_id;

-- name: GroupCapacity :many
-- The capacity of each slot: the agents of the group that can schedule, are alive and
-- have no node label value the group does not select.
SELECT t.id AS slot_type_id, t.slot_name, sum(ar.capacity)::float8 AS capacity
FROM agents a
JOIN agent_resources ar ON ar.agent_id = a.id
JOIN resource_slot_types t ON t.id = ar.resource_slot_type_id
JOIN runtime_objects ro ON ro.target_type = 'agent' AND ro.target_id = a.id
WHERE a.resource_group_id = @resource_group_id AND a.schedulable AND ro.observed_state = 'alive'
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
GROUP BY t.id, t.slot_name
ORDER BY t.slot_name;

-- name: SetDomainBucketCapacities :exec
-- Sets the capacity of the slot rows of the buckets of the resource group: every bucket when
-- @every, else the buckets in @bucket_ids. The rows are locked by bucket and slot, the order the
-- usage inserts take them in.
WITH locked AS (
    SELECT s.usage_bucket_id, s.resource_slot_type_id
    FROM domain_usage_bucket_slots s
    JOIN domain_usage_buckets b ON b.id = s.usage_bucket_id
    WHERE b.resource_group_id = @resource_group_id AND s.resource_slot_type_id = ANY(@slot_type_ids::uuid[])
        AND (@every::boolean OR b.id = ANY(@bucket_ids::uuid[]))
    ORDER BY s.usage_bucket_id, s.resource_slot_type_id
    FOR UPDATE OF s
)
UPDATE domain_usage_bucket_slots s
SET capacity = c.capacity
FROM locked l, (SELECT unnest(@slot_type_ids::uuid[]) AS slot_type_id, unnest(@capacities::float8[]) AS capacity) AS c
WHERE s.usage_bucket_id = l.usage_bucket_id AND s.resource_slot_type_id = l.resource_slot_type_id
    AND c.slot_type_id = s.resource_slot_type_id AND s.capacity IS DISTINCT FROM c.capacity::numeric(24,6);

-- name: SetProjectBucketCapacities :exec
-- Sets the capacity of the slot rows of the buckets of the resource group: every bucket when
-- @every, else the buckets in @bucket_ids. The rows are locked by bucket and slot, the order the
-- usage inserts take them in.
WITH locked AS (
    SELECT s.usage_bucket_id, s.resource_slot_type_id
    FROM project_usage_bucket_slots s
    JOIN project_usage_buckets b ON b.id = s.usage_bucket_id
    WHERE b.resource_group_id = @resource_group_id AND s.resource_slot_type_id = ANY(@slot_type_ids::uuid[])
        AND (@every::boolean OR b.id = ANY(@bucket_ids::uuid[]))
    ORDER BY s.usage_bucket_id, s.resource_slot_type_id
    FOR UPDATE OF s
)
UPDATE project_usage_bucket_slots s
SET capacity = c.capacity
FROM locked l, (SELECT unnest(@slot_type_ids::uuid[]) AS slot_type_id, unnest(@capacities::float8[]) AS capacity) AS c
WHERE s.usage_bucket_id = l.usage_bucket_id AND s.resource_slot_type_id = l.resource_slot_type_id
    AND c.slot_type_id = s.resource_slot_type_id AND s.capacity IS DISTINCT FROM c.capacity::numeric(24,6);

-- name: SetUserBucketCapacities :exec
-- Sets the capacity of the slot rows of the buckets of the resource group: every bucket when
-- @every, else the buckets in @bucket_ids. The rows are locked by bucket and slot, the order the
-- usage inserts take them in.
WITH locked AS (
    SELECT s.usage_bucket_id, s.resource_slot_type_id
    FROM user_usage_bucket_slots s
    JOIN user_usage_buckets b ON b.id = s.usage_bucket_id
    WHERE b.resource_group_id = @resource_group_id AND s.resource_slot_type_id = ANY(@slot_type_ids::uuid[])
        AND (@every::boolean OR b.id = ANY(@bucket_ids::uuid[]))
    ORDER BY s.usage_bucket_id, s.resource_slot_type_id
    FOR UPDATE OF s
)
UPDATE user_usage_bucket_slots s
SET capacity = c.capacity
FROM locked l, (SELECT unnest(@slot_type_ids::uuid[]) AS slot_type_id, unnest(@capacities::float8[]) AS capacity) AS c
WHERE s.usage_bucket_id = l.usage_bucket_id AND s.resource_slot_type_id = l.resource_slot_type_id
    AND c.slot_type_id = s.resource_slot_type_id AND s.capacity IS DISTINCT FROM c.capacity::numeric(24,6);

-- name: DomainWeights :many
SELECT f.domain_id, (f.weight IS NULL)::boolean AS uses_default, COALESCE(f.weight, 0)::float8 AS weight
FROM domain_fair_shares f
WHERE f.resource_group_id = @resource_group_id;

-- name: ProjectWeights :many
SELECT f.project_id, p.domain_id, (f.weight IS NULL)::boolean AS uses_default, COALESCE(f.weight, 0)::float8 AS weight
FROM project_fair_shares f
JOIN projects p ON p.id = f.project_id
WHERE f.resource_group_id = @resource_group_id;

-- name: UserWeights :many
SELECT f.user_id, f.project_id, p.domain_id, (f.weight IS NULL)::boolean AS uses_default, COALESCE(f.weight, 0)::float8 AS weight
FROM user_fair_shares f
JOIN projects p ON p.id = f.project_id
WHERE f.resource_group_id = @resource_group_id;

-- name: DomainUsage :many
-- The usage of the domains that exist, by day and slot, within the lookback.
SELECT b.domain_id, b.period_start, t.slot_name, s.resource_usage::float8 AS usage
FROM domain_usage_buckets b
JOIN domains d ON d.id = b.domain_id
JOIN domain_usage_bucket_slots s ON s.usage_bucket_id = b.id
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE b.resource_group_id = @resource_group_id AND b.period_start BETWEEN @first_day::date AND @last_day::date;

-- name: ProjectUsage :many
SELECT b.project_id, p.domain_id, b.period_start, t.slot_name, s.resource_usage::float8 AS usage
FROM project_usage_buckets b
JOIN projects p ON p.id = b.project_id
JOIN project_usage_bucket_slots s ON s.usage_bucket_id = b.id
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE b.resource_group_id = @resource_group_id AND b.period_start BETWEEN @first_day::date AND @last_day::date;

-- name: UserUsage :many
SELECT b.user_id, b.project_id, p.domain_id, b.period_start, t.slot_name, s.resource_usage::float8 AS usage
FROM user_usage_buckets b
JOIN users u ON u.id = b.user_id
JOIN projects p ON p.id = b.project_id
JOIN user_usage_bucket_slots s ON s.usage_bucket_id = b.id
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE b.resource_group_id = @resource_group_id AND b.period_start BETWEEN @first_day::date AND @last_day::date;

-- name: UpsertDomainShares :exec
-- Writes the calculation and leaves the weight.
INSERT INTO domain_fair_shares (resource_group_id, domain_id, fair_share_factor, normalized_usage, lookback_start, lookback_end, last_calculated_at)
SELECT @resource_group_id::uuid, u.domain_id, u.factor::numeric, LEAST(u.normalized::numeric, 99.999999),
    @lookback_start::date, @lookback_end::date, @calculated_at::timestamptz
FROM (SELECT unnest(@domain_ids::uuid[]) AS domain_id, unnest(@factors::float8[]) AS factor, unnest(@normalized::float8[]) AS normalized) AS u
WHERE true
ON CONFLICT (resource_group_id, domain_id) DO UPDATE SET
    fair_share_factor = EXCLUDED.fair_share_factor, normalized_usage = EXCLUDED.normalized_usage,
    lookback_start = EXCLUDED.lookback_start, lookback_end = EXCLUDED.lookback_end,
    last_calculated_at = EXCLUDED.last_calculated_at, updated_at = now();

-- name: UpsertProjectShares :exec
INSERT INTO project_fair_shares (resource_group_id, project_id, fair_share_factor, normalized_usage, lookback_start, lookback_end, last_calculated_at)
SELECT @resource_group_id::uuid, u.project_id, u.factor::numeric, LEAST(u.normalized::numeric, 99.999999),
    @lookback_start::date, @lookback_end::date, @calculated_at::timestamptz
FROM (SELECT unnest(@project_ids::uuid[]) AS project_id, unnest(@factors::float8[]) AS factor, unnest(@normalized::float8[]) AS normalized) AS u
WHERE true
ON CONFLICT (resource_group_id, project_id) DO UPDATE SET
    fair_share_factor = EXCLUDED.fair_share_factor, normalized_usage = EXCLUDED.normalized_usage,
    lookback_start = EXCLUDED.lookback_start, lookback_end = EXCLUDED.lookback_end,
    last_calculated_at = EXCLUDED.last_calculated_at, updated_at = now();

-- name: UpsertUserShares :exec
INSERT INTO user_fair_shares (resource_group_id, user_id, project_id, fair_share_factor, normalized_usage, scheduling_rank, lookback_start, lookback_end, last_calculated_at)
SELECT @resource_group_id::uuid, u.user_id, u.project_id, u.factor::numeric, LEAST(u.normalized::numeric, 99.999999), u.scheduling_rank,
    @lookback_start::date, @lookback_end::date, @calculated_at::timestamptz
FROM (SELECT unnest(@user_ids::uuid[]) AS user_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@factors::float8[]) AS factor, unnest(@normalized::float8[]) AS normalized, unnest(@ranks::int[]) AS scheduling_rank) AS u
WHERE true
ON CONFLICT (resource_group_id, user_id, project_id) DO UPDATE SET
    fair_share_factor = EXCLUDED.fair_share_factor, normalized_usage = EXCLUDED.normalized_usage,
    scheduling_rank = EXCLUDED.scheduling_rank, lookback_start = EXCLUDED.lookback_start, lookback_end = EXCLUDED.lookback_end,
    last_calculated_at = EXCLUDED.last_calculated_at, updated_at = now();

-- name: DeleteDomainShareSlots :exec
DELETE FROM domain_fair_share_slots
WHERE fair_share_id IN (SELECT f.id FROM domain_fair_shares f WHERE f.resource_group_id = @resource_group_id);

-- name: DeleteProjectShareSlots :exec
DELETE FROM project_fair_share_slots
WHERE fair_share_id IN (SELECT f.id FROM project_fair_shares f WHERE f.resource_group_id = @resource_group_id);

-- name: DeleteUserShareSlots :exec
DELETE FROM user_fair_share_slots
WHERE fair_share_id IN (SELECT f.id FROM user_fair_shares f WHERE f.resource_group_id = @resource_group_id);

-- name: InsertDomainShareSlots :exec
INSERT INTO domain_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, u.usage::numeric
FROM (SELECT unnest(@domain_ids::uuid[]) AS domain_id, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
JOIN domain_fair_shares f ON f.resource_group_id = @resource_group_id AND f.domain_id = u.domain_id
JOIN resource_slot_types t ON t.slot_name = u.slot_name;

-- name: InsertProjectShareSlots :exec
INSERT INTO project_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, u.usage::numeric
FROM (SELECT unnest(@project_ids::uuid[]) AS project_id, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
JOIN project_fair_shares f ON f.resource_group_id = @resource_group_id AND f.project_id = u.project_id
JOIN resource_slot_types t ON t.slot_name = u.slot_name;

-- name: InsertUserShareSlots :exec
INSERT INTO user_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, u.usage::numeric
FROM (SELECT unnest(@user_ids::uuid[]) AS user_id, unnest(@project_ids::uuid[]) AS project_id, unnest(@slot_names::text[]) AS slot_name, unnest(@usages::float8[]) AS usage) AS u
JOIN user_fair_shares f ON f.resource_group_id = @resource_group_id AND f.user_id = u.user_id AND f.project_id = u.project_id
JOIN resource_slot_types t ON t.slot_name = u.slot_name;
