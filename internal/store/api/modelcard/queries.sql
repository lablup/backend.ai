-- name: CreateModelCard :one
INSERT INTO model_cards (
    name, project_id, vfolder_id, creator_id, author, title, model_version, description, task, category, architecture,
    framework, label, license, readme, access_level
)
VALUES (
    @name,
    @project_id,
    @vfolder_id,
    sqlc.narg(creator_id),
    sqlc.narg(author),
    sqlc.narg(title),
    sqlc.narg(model_version),
    sqlc.narg(description),
    sqlc.narg(task),
    sqlc.narg(category),
    sqlc.narg(architecture),
    COALESCE(sqlc.narg(framework)::varchar[], '{}'::varchar[]),
    COALESCE(sqlc.narg(label)::varchar[], '{}'::varchar[]),
    sqlc.narg(license),
    sqlc.narg(readme),
    COALESCE(sqlc.narg(access_level)::varchar, 'internal')
)
RETURNING id, name, project_id, vfolder_id, creator_id, author, title, model_version, description, task, category, architecture,
          framework, label, license, readme, access_level, created_at, updated_at;

-- name: GetModelCard :one
SELECT id, name, project_id, vfolder_id, creator_id, author, title, model_version, description, task, category, architecture,
       framework, label, license, readme, access_level, created_at, updated_at
FROM model_cards
WHERE id = @id;

-- name: LockModelCard :one
SELECT id, name, project_id, vfolder_id, creator_id, author, title, model_version, description, task, category, architecture,
       framework, label, license, readme, access_level, created_at, updated_at
FROM model_cards
WHERE id = @id
FOR UPDATE;

-- name: UpdateModelCard :one
UPDATE model_cards
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    vfolder_id = COALESCE(sqlc.narg(vfolder_id)::uuid, vfolder_id),
    author = CASE WHEN @clear_author::boolean THEN NULL ELSE COALESCE(sqlc.narg(author)::varchar, author) END,
    title = CASE WHEN @clear_title::boolean THEN NULL ELSE COALESCE(sqlc.narg(title)::varchar, title) END,
    model_version = CASE WHEN @clear_model_version::boolean THEN NULL ELSE COALESCE(sqlc.narg(model_version)::varchar, model_version) END,
    description = CASE WHEN @clear_description::boolean THEN NULL ELSE COALESCE(sqlc.narg(description)::text, description) END,
    task = CASE WHEN @clear_task::boolean THEN NULL ELSE COALESCE(sqlc.narg(task)::varchar, task) END,
    category = CASE WHEN @clear_category::boolean THEN NULL ELSE COALESCE(sqlc.narg(category)::varchar, category) END,
    architecture = CASE WHEN @clear_architecture::boolean THEN NULL ELSE COALESCE(sqlc.narg(architecture)::varchar, architecture) END,
    framework = COALESCE(sqlc.narg(framework)::varchar[], framework),
    label = COALESCE(sqlc.narg(label)::varchar[], label),
    license = CASE WHEN @clear_license::boolean THEN NULL ELSE COALESCE(sqlc.narg(license)::varchar, license) END,
    readme = CASE WHEN @clear_readme::boolean THEN NULL ELSE COALESCE(sqlc.narg(readme)::text, readme) END,
    access_level = COALESCE(sqlc.narg(access_level)::varchar, access_level),
    updated_at = now()
WHERE id = @id
RETURNING id, name, project_id, vfolder_id, creator_id, author, title, model_version, description, task, category, architecture,
          framework, label, license, readme, access_level, created_at, updated_at;

-- name: DeleteModelCard :execrows
DELETE FROM model_cards
WHERE id = @id;

-- name: ListModelCardRequirements :many
-- The least quantities of model cards, by slot name.
SELECT r.model_card_id AS model_card_id, t.slot_name AS slot_name, r.min_quantity::text AS min_quantity
FROM model_card_resource_requirements r
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE r.model_card_id = ANY(@ids::uuid[])
ORDER BY r.model_card_id, t.slot_name;

-- name: DeleteModelCardRequirements :exec
DELETE FROM model_card_resource_requirements
WHERE model_card_id = @model_card_id;

-- name: CreateModelCardRequirements :exec
INSERT INTO model_card_resource_requirements (model_card_id, resource_slot_type_id, min_quantity)
SELECT @model_card_id, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: ListResourceSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]) AND enabled;

-- name: ProjectIsModelStore :one
SELECT EXISTS (SELECT 1 FROM projects WHERE id = @id AND type = 'model-store');

-- name: VFolderIsModelFolderOfProject :one
-- A virtual folder that is ready, of the model usage mode, and owned by the project.
SELECT EXISTS (SELECT 1 FROM vfolders WHERE id = @id AND project_id = @project_id AND usage_mode = 'model' AND state = 'ready');

-- name: ListProjectsOfDomains :many
SELECT id
FROM projects
WHERE domain_id = ANY(@domain_ids::uuid[]);
