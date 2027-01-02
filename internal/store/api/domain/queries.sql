-- name: CreateDomain :one
INSERT INTO domains (name, description, is_default, state)
VALUES (@name, sqlc.narg(description), false, @state)
RETURNING id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at;

-- name: CreateModelStoreProject :one
INSERT INTO projects (domain_id, name, description, type, resource_policy_id, storage_policy_id, state, total_resource_slots, allowed_vfolder_hosts)
VALUES (
    @domain_id, @name, @description, @type,
    (SELECT rp.id FROM resource_policies rp WHERE rp.is_project_default),
    (SELECT sp.id FROM storage_policies sp WHERE sp.is_project_default), @state, '{}', '{}')
RETURNING id, resource_policy_id, storage_policy_id;

-- name: GetDomain :one
SELECT id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at
FROM domains
WHERE id = @id;

-- name: LockDomain :one
SELECT id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at
FROM domains
WHERE id = @id
FOR UPDATE;

-- name: UpdateDomain :one
UPDATE domains
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at;

-- name: SoftDeleteDomain :one
UPDATE domains
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL
RETURNING id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at;

-- name: RestoreDomain :one
UPDATE domains
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at;

-- name: RequestPurgeDomain :one
UPDATE domains
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, name, description, is_default, resource_policy_id, desired_state, state, created_at, updated_at;

-- name: InsertDomainRegistryRelation :execrows
INSERT INTO domain_container_registry_relations (domain_id, namespace_id)
VALUES (@domain_id, @namespace_id)
ON CONFLICT DO NOTHING;

-- name: DeleteDomainRegistryRelation :execrows
DELETE FROM domain_container_registry_relations
WHERE domain_id = @domain_id AND namespace_id = @namespace_id;

-- name: DomainRegistryRelationExists :one
SELECT EXISTS (
    SELECT 1
    FROM domain_container_registry_relations
    WHERE domain_id = @domain_id AND namespace_id = @namespace_id
);

-- name: ListExistingRegistries :many
SELECT id
FROM container_registry_namespaces
WHERE id = ANY(@ids::uuid[]);

-- name: ListRelatedRegistries :many
SELECT DISTINCT namespace_id
FROM domain_container_registry_relations
WHERE domain_id = ANY(@domain_ids::uuid[])
  AND (cardinality(@included::uuid[]) = 0 OR namespace_id = ANY(@included::uuid[]))
  AND NOT (namespace_id = ANY(@excluded::uuid[]));
