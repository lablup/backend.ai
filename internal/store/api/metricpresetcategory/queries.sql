-- name: CreateMetricPresetCategory :one
INSERT INTO metric_preset_categories (name, description)
VALUES (@name, sqlc.narg(description))
RETURNING id, name, description, created_at, updated_at;

-- name: CreateMetricPresetCategoryWithID :one
INSERT INTO metric_preset_categories (id, name, description)
VALUES (@id, @name, sqlc.narg(description))
RETURNING id, name, description, created_at, updated_at;

-- name: LookupMetricPresetCategoryIDByName :many
SELECT id
FROM metric_preset_categories
WHERE name = @name;

-- name: GetMetricPresetCategory :one
SELECT id, name, description, created_at, updated_at
FROM metric_preset_categories
WHERE id = @id;

-- name: LockMetricPresetCategory :one
SELECT id, name, description, created_at, updated_at
FROM metric_preset_categories
WHERE id = @id
FOR UPDATE;

-- name: UpdateMetricPresetCategory :one
UPDATE metric_preset_categories
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, created_at, updated_at;

-- name: PurgeMetricPresetCategory :execrows
DELETE FROM metric_preset_categories
WHERE id = @id;

-- name: ListMetricPresetCategoriesByIDs :many
SELECT id, name, description, created_at, updated_at
FROM metric_preset_categories
WHERE id = ANY(@ids::uuid[]);
