-- name: CreateMetricPreset :one
INSERT INTO metric_presets (
    name, description, rank, category_id, target_type, metric_name, query_template, time_window, filter_labels, group_labels
)
VALUES (
    @name, sqlc.narg(description), @rank, sqlc.narg(category_id), sqlc.narg(target_type), @metric_name,
    @query_template, sqlc.narg(time_window), @filter_labels::text[], @group_labels::text[]
)
RETURNING id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at;

-- name: CreateMetricPresetWithID :one
INSERT INTO metric_presets (
    id, name, description, rank, category_id, target_type, metric_name, query_template, time_window, filter_labels, group_labels
)
VALUES (
    @id, @name, sqlc.narg(description), @rank, sqlc.narg(category_id), sqlc.narg(target_type), @metric_name,
    @query_template, sqlc.narg(time_window), @filter_labels::text[], @group_labels::text[]
)
RETURNING id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at;

-- name: LookupMetricPresetIDByIdentity :many
SELECT id
FROM metric_presets
WHERE name = @name AND metric_name = @metric_name AND category_id IS NOT DISTINCT FROM sqlc.narg(category_id)::uuid
ORDER BY created_at, id
LIMIT 1;

-- name: FillMetricPresetSeedCategory :one
UPDATE metric_presets
SET category_id = @category_id, updated_at = now()
WHERE id = @id AND category_id IS NULL AND updated_at = created_at
RETURNING id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at;

-- name: ListExistingMetricPresetCategoryIDs :many
SELECT id
FROM metric_preset_categories
WHERE id = ANY(@ids::uuid[]);

-- name: GetMetricPreset :one
SELECT id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at
FROM metric_presets
WHERE id = @id;

-- name: LockMetricPreset :one
SELECT id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at
FROM metric_presets
WHERE id = @id
FOR UPDATE;

-- name: UpdateMetricPreset :one
UPDATE metric_presets
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    rank = COALESCE(sqlc.narg(rank)::integer, rank),
    category_id = CASE
        WHEN @clear_category::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(category_id)::uuid, category_id)
    END,
    target_type = COALESCE(sqlc.narg(target_type)::varchar, target_type),
    metric_name = COALESCE(sqlc.narg(metric_name)::varchar, metric_name),
    query_template = COALESCE(sqlc.narg(query_template)::text, query_template),
    time_window = CASE
        WHEN @clear_time_window::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(time_window)::varchar, time_window)
    END,
    filter_labels = COALESCE(sqlc.narg(filter_labels)::text[], filter_labels),
    group_labels = COALESCE(sqlc.narg(group_labels)::text[], group_labels),
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at;

-- name: MetricPresetUsedByScalingRule :one
-- deployment_auto_scaling_rules has no index on metric_preset_id: delete the mark when it has one.
/* @sqlc-vet-disable */
SELECT EXISTS (SELECT 1 FROM deployment_auto_scaling_rules WHERE metric_preset_id = @id);

-- name: MetricPresetUsedByIdleChecker :one
SELECT EXISTS (SELECT 1 FROM idle_checkers WHERE metric_preset_id = @id);

-- name: PurgeMetricPreset :execrows
DELETE FROM metric_presets
WHERE id = @id;

-- name: ListMetricPresetsByIDs :many
SELECT id, name, description, rank, category_id, target_type, metric_name, query_template, time_window,
    filter_labels, group_labels, created_at, updated_at
FROM metric_presets
WHERE id = ANY(@ids::uuid[]);
