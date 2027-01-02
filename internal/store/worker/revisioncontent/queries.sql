-- name: ListIncompleteRevisions :many
-- The revisions of the deployments that are not ending whose content is not complete, after an
-- id in the order of the ids. A model revision is listed once it has its ports: the fill of
-- the ports also writes its command and its environment.
SELECT v.id
FROM deployment_revisions v
JOIN deployments d ON d.id = v.deployment_id
WHERE v.id > @after::uuid
    AND NOT v.content_complete
    AND d.state <> 'terminated' AND d.desired_state <> 'terminated'
    AND NOT EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM deployment_revision_ports p WHERE p.deployment_revision_id = v.id))
ORDER BY v.id
LIMIT @lim;

-- name: LockDeploymentOfRevision :many
-- The deployment is locked before its revision, as the API server locks them.
SELECT d.id
FROM deployments d
WHERE d.id = (SELECT v.deployment_id FROM deployment_revisions v WHERE v.id = @revision_id)
FOR NO KEY UPDATE;

-- name: LockIncompleteRevision :many
SELECT v.id
FROM deployment_revisions v
WHERE v.id = @id AND NOT v.content_complete
FOR NO KEY UPDATE;

-- name: GetRevisionToComplete :one
SELECT d.id AS deployment_id, d.state AS deployment_state, d.owner_id, d.project_id, d.domain_id, d.resource_group_id,
    v.image_id, v.environ, v.resource_opts, v.bootstrap_script, v.cuda_devices,
    EXISTS (SELECT 1 FROM deployment_revision_resource_slots s WHERE s.deployment_revision_id = v.id) AS has_slots,
    -- A mount of a removed vfolder has none and no replica takes it.
    EXISTS (SELECT 1 FROM deployment_revision_mounts m WHERE m.deployment_revision_id = v.id AND m.vfolder_id IS NOT NULL) AS has_mounts
FROM deployment_revisions v
JOIN deployments d ON d.id = v.deployment_id
WHERE v.id = @id;

-- name: GetOwner :one
SELECT u.state, u.role, u.domain_id
FROM users u
WHERE u.id = @id;

-- name: TargetsExist :one
-- Whether the rows the session profiles are read from exist.
SELECT EXISTS (SELECT 1 FROM projects p WHERE p.id = @project_id)
    AND EXISTS (SELECT 1 FROM domains d WHERE d.id = @domain_id)
    AND EXISTS (SELECT 1 FROM resource_groups g WHERE g.id = @resource_group_id) AS found;

-- name: GetCudaShareUnit :one
SELECT COALESCE(sp.cuda_share_unit_memory, 0)::bigint AS unit
FROM resource_groups g
LEFT JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
WHERE g.id = @id;

-- name: GetImage :one
-- service_ports is the label an administrator set, or else the scanned one.
SELECT entrypoint, cmd,
    COALESCE(CASE WHEN label_overrides ? @label::text THEN label_overrides ->> @label::text ELSE labels ->> @label::text END, '')::text AS service_ports
FROM images
WHERE id = @id;

-- name: ListLiveVFolders :many
SELECT id, name
FROM vfolders
WHERE id = ANY(@ids::uuid[]) AND state NOT IN ('deleted', 'purging');

-- name: ListEnabledSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]) AND enabled;

-- name: InsertSlot :exec
INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
VALUES (@revision_id, @resource_slot_type_id, @quantity::numeric);

-- name: InsertMount :exec
INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
VALUES (@revision_id, @vfolder_id, @mount_destination, @mount_permission, @subpath);

-- name: CompleteRevision :exec
UPDATE deployment_revisions
SET content_complete = true, container_uid = sqlc.narg(container_uid), container_main_gid = sqlc.narg(container_main_gid),
    supplementary_gids = @supplementary_gids::integer[], use_sudo = @use_sudo,
    interpolation_delimiters = sqlc.narg(interpolation_delimiters)::jsonb, image_command = sqlc.narg(image_command)::text[],
    image_service_ports = @image_service_ports, environ = @environ::jsonb, resource_opts = @resource_opts::jsonb,
    bootstrap_script = sqlc.narg(bootstrap_script), cuda_devices = @cuda_devices
WHERE id = @id;

-- name: RestartDeployingClock :exec
-- The deploying timeout does not count the time the target revision was incomplete.
UPDATE deployments
SET state_changed_at = now()
WHERE id = @id AND state = 'deploying' AND target_revision_id = @revision_id::uuid;
