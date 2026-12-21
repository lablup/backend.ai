-- name: GetImage :one
SELECT id, name, registry, project, image, tag, architecture, config_digest, size_bytes,
       is_local, type::text AS type, accelerators, labels, label_overrides, customized,
       creator_id, namespace_id, desired_state, state, last_used_at, created_at, updated_at
FROM images
WHERE id = @id;

-- name: LockImage :one
SELECT id, state, desired_state
FROM images
WHERE id = @id
FOR UPDATE;

-- name: UpdateImage :one
UPDATE images
SET type = COALESCE(sqlc.narg(type)::text::imagetype, type),
    label_overrides = COALESCE(sqlc.narg(label_overrides)::jsonb, label_overrides),
    accelerators = COALESCE(sqlc.narg(accelerators)::varchar, accelerators),
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id;

-- name: SoftDeleteImage :one
UPDATE images
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL
RETURNING id;

-- name: RestoreImage :one
UPDATE images
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE images.id = @id AND images.state = 'deleted' AND images.desired_state IS NULL
    AND EXISTS (SELECT 1 FROM container_registry_namespaces n WHERE n.id = images.namespace_id AND n.state = 'ready')
RETURNING images.id;

-- name: RequestPurgeImage :one
UPDATE images
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id;

-- name: NamespaceIsReady :one
SELECT n.state = 'ready' AS ready
FROM images i
JOIN container_registry_namespaces n ON n.id = i.namespace_id
WHERE i.id = @id
FOR SHARE OF n;

-- name: ImageUsedByPreset :one
SELECT EXISTS (SELECT 1 FROM deployment_revision_presets p WHERE p.image_id = @id) AS used;

-- name: ListImageLimits :many
-- A bound that is NULL is the empty text.
SELECT l.image_id, t.slot_name, COALESCE(trim_scale(l.min)::text, '')::text AS min, COALESCE(trim_scale(l.max)::text, '')::text AS max
FROM image_resource_limits l
JOIN resource_slot_types t ON t.id = l.resource_slot_type_id
WHERE l.image_id = ANY(@image_ids::uuid[])
ORDER BY l.image_id, t.slot_name;

-- name: DeleteImageLimits :exec
DELETE FROM image_resource_limits
WHERE image_id = @image_id;

-- name: InsertImageLimits :execrows
-- limits is a JSON array of objects with slot_name, min and max, the bounds as text, empty for none.
INSERT INTO image_resource_limits (image_id, resource_slot_type_id, min, max)
SELECT @image_id::uuid, t.id, NULLIF(u.min, '')::numeric, NULLIF(u.max, '')::numeric
FROM jsonb_to_recordset(@limits::jsonb) AS u(slot_name text, min text, max text)
JOIN resource_slot_types t ON t.slot_name = u.slot_name;

-- name: InsertImageAlias :many
INSERT INTO image_aliases (image_id, alias)
VALUES (@image_id, @alias)
ON CONFLICT DO NOTHING
RETURNING id, image_id, alias;

-- name: GetImageAlias :one
SELECT id, image_id, alias
FROM image_aliases
WHERE id = @id;

-- name: DeleteImageAlias :execrows
DELETE FROM image_aliases
WHERE id = @id;

-- name: ExistingNamespaceIDs :many
SELECT id
FROM container_registry_namespaces
WHERE id = ANY(@ids::uuid[]);

-- name: ListPublicNamespaceIDs :many
SELECT id
FROM container_registry_namespaces
WHERE is_global
ORDER BY id;

-- name: ProjectExists :one
SELECT EXISTS (SELECT 1 FROM projects WHERE id = @id)::boolean AS found;

-- name: ListProjectImageNamespaceIDs :many
-- The namespaces whose images a project may use: the public ones, the ones related to the
-- project and the ones related to its domain.
SELECT id
FROM container_registry_namespaces
WHERE is_global
UNION
SELECT namespace_id
FROM project_container_registry_relations
WHERE project_id = @project_id
UNION
SELECT d.namespace_id
FROM domain_container_registry_relations d
JOIN projects p ON p.domain_id = d.domain_id
WHERE p.id = @project_id
ORDER BY 1;

-- name: ListAgentImageIDs :many
SELECT image_id
FROM agent_image_relations
WHERE agent_id = @agent_id
ORDER BY image_id;

-- name: ListImageSessionIDs :many
SELECT DISTINCT kernel_groups.session_id
FROM kernel_groups
WHERE kernel_groups.image_id = @image_id;
