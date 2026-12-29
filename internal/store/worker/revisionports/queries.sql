-- name: ListPortlessRevisions :many
-- The model revisions with no port after @after, in the order of their ids.
-- The model folder is given for a vfolder that is ready on a volume. A resolved definition of the
-- model revision is the stored one.
SELECT v.id, COALESCE(CASE WHEN m.model_definition_resolved THEN m.model_definition_override END, v.model_definition)::jsonb AS model_definition,
    v.model_definition_override, r.default_model_definition, r.reads_vfolder_config_files,
    v.model_vfolder_id, COALESCE(v.model_definition_path, '')::text AS model_definition_path,
    COALESCE(f.quota_scope_id, '')::text AS quota_scope_id, COALESCE(f.relative_path, '')::text AS relative_path,
    COALESCE(sv.name, '')::text AS volume_name,
    d.id::text AS served_name, d.name::text AS deployment_name, r.name AS variant_name, r.metrics_port, r.metrics_path,
    v.startup_command, v.bootstrap_script, v.environ, v.model_mount_destination
FROM deployment_revisions v
JOIN deployments d ON d.id = v.deployment_id
JOIN runtime_variants r ON r.id = v.runtime_variant_id
LEFT JOIN model_revisions m ON m.deployment_revision_id = v.id
LEFT JOIN vfolders f ON f.id = v.model_vfolder_id AND f.state = 'ready' AND f.unmanaged_path IS NULL
LEFT JOIN storage_volumes sv ON sv.id = f.storage_volume_id AND sv.state <> 'deleted'
WHERE v.id > @after::uuid
    AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id)
ORDER BY v.id
LIMIT @lim;

-- name: ListPresetValues :many
-- The preset values of the model revisions of the deployment revisions.
SELECT m.deployment_revision_id, p.runtime_variant_preset_id, p.preset_target, p.value_type, p.key, p.value
FROM model_revision_preset_values p
JOIN model_revisions m ON m.id = p.model_revision_id
WHERE m.deployment_revision_id = ANY(@revision_ids::uuid[]);

-- name: LockDeploymentOfRevision :many
-- The deployment is locked before its revision, as the API server locks them.
SELECT d.id
FROM deployments d
WHERE d.id = (SELECT v.deployment_id FROM deployment_revisions v WHERE v.id = @revision_id)
FOR NO KEY UPDATE;

-- name: LockRevision :many
SELECT v.deployment_id
FROM deployment_revisions v
WHERE v.id = @id
FOR NO KEY UPDATE;

-- name: RevisionHasPorts :one
SELECT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = @revision_id) AS found;

-- name: InsertPort :exec
INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
VALUES (@revision_id, @position, @port, @protocol);

-- name: SetHealthCheck :exec
-- A health check the revision holds already stays.
UPDATE deployment_revisions
SET health_check_port = @health_check_port::int,
    health_check_path = @health_check_path::varchar,
    health_check_interval = @health_check_interval::float8,
    health_check_max_retries = @health_check_max_retries::int,
    health_check_initial_delay = @health_check_initial_delay::float8,
    health_check_max_wait_time = @health_check_max_wait_time::float8,
    health_check_expected_status_code = @health_check_expected_status_code::int
WHERE id = @id AND health_check_port IS NULL;

-- name: SetCommand :exec
UPDATE deployment_revisions
SET startup_command = sqlc.narg(startup_command), bootstrap_script = sqlc.narg(bootstrap_script), environ = @environ::jsonb,
    metrics_port = sqlc.narg(metrics_port), metrics_path = sqlc.narg(metrics_path)
WHERE id = @id;

-- name: SetModelMountDestination :exec
-- The mount of the model folder of a revision main made, moved to where the model definition reads it.
UPDATE deployment_revision_mounts m
SET mount_destination = @destination::varchar
FROM deployment_revisions v
WHERE v.id = @id AND m.deployment_revision_id = v.id AND m.vfolder_id = v.model_vfolder_id
    AND m.mount_destination = v.model_mount_destination;

-- name: MarkRouteChanged :exec
-- The route of the deployment is put again with the ports just filled.
UPDATE deployments
SET route_changed_at = clock_timestamp()
WHERE id = @id;
