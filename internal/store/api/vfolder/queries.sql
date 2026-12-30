-- name: GetVFolder :one
SELECT id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at
FROM vfolders
WHERE id = @id;

-- name: GetVFolders :many
SELECT id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at
FROM vfolders
WHERE id = ANY(@ids::uuid[]);

-- name: LockVFolder :one
SELECT id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at
FROM vfolders
WHERE id = @id
FOR UPDATE;

-- name: CreateVFolder :one
INSERT INTO vfolders (name, project_id, storage_volume_id, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state)
VALUES (@name, @project_id, @storage_volume_id, @quota_scope_id, @usage_mode, @default_mount_permission, @cloneable, @creator_id, sqlc.narg(source_vfolder_id), 'creating')
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: LockProjectForCreate :one
-- The project row is held until the end of the transaction, so the creates of one project count one after the other.
SELECT p.id, p.type, p.state, p.domain_id, p.creator_id, p.storage_policy_id
FROM projects p
WHERE p.id = @id
FOR NO KEY UPDATE;

-- name: DomainHasCountLimit :one
-- Whether the storage policy of the domain, or one of the policies it connects on a storage group, limits the number of vfolders.
SELECT (
    EXISTS (SELECT 1 FROM domains d JOIN storage_policies sp ON sp.id = d.storage_policy_id WHERE d.id = @id AND sp.max_vfolder_count IS NOT NULL)
    OR EXISTS (SELECT 1 FROM domain_storage_group_assignments a JOIN storage_policies sp ON sp.id = a.storage_policy_id WHERE a.domain_id = @id AND sp.max_vfolder_count IS NOT NULL)
)::bool AS limited;

-- name: LockDomainForCreate :one
SELECT d.id
FROM domains d
WHERE d.id = @id
FOR NO KEY UPDATE;

-- name: PersonalProjectOfUser :one
SELECT id
FROM projects
WHERE type = 'personal' AND creator_id = @user_id;

-- name: GetVolumeForCreate :one
SELECT id, state, storage_group_id
FROM storage_volumes
WHERE id = @id;

-- name: VolumeAllows :one
-- Whether a storage policy that applies to the user, the owner and the domain holds the permission: the policy of each, and the policy of each on the storage group of the volume.
WITH owner AS (
    SELECT sqlc.narg(owner_user_id)::uuid AS user_id
), policy AS (
    SELECT u.storage_policy_id AS id FROM users u WHERE u.id = @actor_id
    UNION SELECT o.storage_policy_id FROM users o JOIN owner ON o.id = owner.user_id
    UNION SELECT p.storage_policy_id FROM projects p WHERE p.id = @project_id AND sqlc.narg(owner_user_id)::uuid IS NULL
    UNION SELECT d.storage_policy_id FROM domains d WHERE d.id = @domain_id
    UNION SELECT a.storage_policy_id FROM user_storage_group_assignments a WHERE a.storage_group_id = sqlc.narg(group_id)::uuid AND (a.user_id = @actor_id OR a.user_id = sqlc.narg(owner_user_id)::uuid)
    UNION SELECT a.storage_policy_id FROM project_storage_group_assignments a WHERE a.storage_group_id = sqlc.narg(group_id)::uuid AND a.project_id = @project_id
    UNION SELECT a.storage_policy_id FROM domain_storage_group_assignments a WHERE a.storage_group_id = sqlc.narg(group_id)::uuid AND a.domain_id = @domain_id
)
SELECT COALESCE(bool_or(@permission::text = ANY(sp.permissions)), false)::bool AS allowed
FROM policy
JOIN storage_policies sp ON sp.id = policy.id;

-- name: CountLimitViolation :one
-- The first limit of the number of vfolders the create reaches: kind is project, user or domain, and over is total or group. A vfolder that is purging is not counted. NULL is no limit.
WITH target AS (
    SELECT 'project'::text AS kind, p.id AS tid, p.storage_policy_id AS pol
    FROM projects p WHERE p.id = @project_id AND sqlc.narg(owner_user_id)::uuid IS NULL
    UNION ALL
    SELECT 'user', u.id, u.storage_policy_id FROM users u WHERE u.id = sqlc.narg(owner_user_id)::uuid
    UNION ALL
    SELECT 'domain', d.id, d.storage_policy_id FROM domains d WHERE d.id = @domain_id
), limits AS (
    SELECT t.kind, t.tid,
        (SELECT sp.max_vfolder_count FROM storage_policies sp WHERE sp.id = t.pol) AS total_max,
        (SELECT sp.max_vfolder_count FROM storage_policies sp WHERE sp.id = CASE t.kind
            WHEN 'project' THEN (SELECT a.storage_policy_id FROM project_storage_group_assignments a WHERE a.project_id = t.tid AND a.storage_group_id = sqlc.narg(group_id)::uuid)
            WHEN 'user' THEN (SELECT a.storage_policy_id FROM user_storage_group_assignments a WHERE a.user_id = t.tid AND a.storage_group_id = sqlc.narg(group_id)::uuid)
            ELSE (SELECT a.storage_policy_id FROM domain_storage_group_assignments a WHERE a.domain_id = t.tid AND a.storage_group_id = sqlc.narg(group_id)::uuid)
        END) AS group_max
    FROM target t
), counted AS (
    SELECT l.kind, l.total_max, l.group_max,
        CASE WHEN l.total_max IS NOT NULL THEN CASE l.kind
            WHEN 'domain' THEN (SELECT count(*) FROM vfolders v JOIN projects pp ON pp.id = v.project_id WHERE pp.domain_id = l.tid AND v.state <> 'purging')
            ELSE (SELECT count(*) FROM vfolders v WHERE v.project_id = @project_id AND v.state <> 'purging')
        END END AS total_count,
        CASE WHEN l.group_max IS NOT NULL THEN CASE l.kind
            WHEN 'domain' THEN (SELECT count(*) FROM vfolders v JOIN projects pp ON pp.id = v.project_id JOIN storage_volumes sv ON sv.id = v.storage_volume_id WHERE pp.domain_id = l.tid AND v.state <> 'purging' AND sv.storage_group_id = sqlc.narg(group_id)::uuid)
            ELSE (SELECT count(*) FROM vfolders v JOIN storage_volumes sv ON sv.id = v.storage_volume_id WHERE v.project_id = @project_id AND v.state <> 'purging' AND sv.storage_group_id = sqlc.narg(group_id)::uuid)
        END END AS group_count
    FROM limits l
)
SELECT x.kind::text AS kind, x.over::text AS over
FROM (
    SELECT l.kind, 'total' AS over FROM counted l WHERE l.total_max IS NOT NULL AND l.total_count >= l.total_max
    UNION ALL
    SELECT l.kind, 'group' FROM counted l WHERE l.group_max IS NOT NULL AND l.group_count >= l.group_max
) x
LIMIT 1;

-- name: DefaultStorageVolume :one
-- The default volume of the storage profile of the owner (the user of a personal project, else the project), then of the domain.
SELECT t.v::uuid AS storage_volume_id FROM (SELECT COALESCE(
    (SELECT pr.default_storage_volume_id FROM storage_profiles pr JOIN users u ON u.storage_profile_id = pr.id WHERE u.id = sqlc.narg(owner_user_id)::uuid),
    (SELECT pr.default_storage_volume_id FROM storage_profiles pr JOIN projects p ON p.storage_profile_id = pr.id WHERE p.id = @project_id AND sqlc.narg(owner_user_id)::uuid IS NULL),
    (SELECT pr.default_storage_volume_id FROM storage_profiles pr JOIN domains d ON d.storage_profile_id = pr.id WHERE d.id = @domain_id)
) AS v) t WHERE t.v IS NOT NULL;

-- name: DefaultMountPermissionOfProfile :one
-- The default mount permission of the owner, then of the domain: the profile connected on the storage group of the volume, then the profile of the target. NULL names none.
SELECT t.v::text AS default_mount_permission FROM (SELECT COALESCE(
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN user_storage_group_assignments a ON a.storage_profile_id = pr.id WHERE a.user_id = sqlc.narg(owner_user_id)::uuid AND a.storage_group_id = sqlc.narg(group_id)::uuid),
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN users u ON u.storage_profile_id = pr.id WHERE u.id = sqlc.narg(owner_user_id)::uuid),
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN project_storage_group_assignments a ON a.storage_profile_id = pr.id WHERE a.project_id = sqlc.arg(project_id)::uuid AND sqlc.narg(owner_user_id)::uuid IS NULL AND a.storage_group_id = sqlc.narg(group_id)::uuid),
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN projects p ON p.storage_profile_id = pr.id WHERE p.id = @project_id AND sqlc.narg(owner_user_id)::uuid IS NULL),
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN domain_storage_group_assignments a ON a.storage_profile_id = pr.id WHERE a.domain_id = @domain_id AND a.storage_group_id = sqlc.narg(group_id)::uuid),
    (SELECT pr.default_mount_permission FROM storage_profiles pr JOIN domains d ON d.storage_profile_id = pr.id WHERE d.id = @domain_id)
) AS v) t WHERE t.v IS NOT NULL;

-- name: InsertMountPolicy :exec
INSERT INTO vfolder_user_mount_policies (vfolder_id, user_id, permission)
VALUES (@vfolder_id, @user_id, @permission)
ON CONFLICT (vfolder_id, user_id) DO NOTHING;

-- name: UpsertMountPolicy :one
INSERT INTO vfolder_user_mount_policies (vfolder_id, user_id, permission)
VALUES (@vfolder_id, @user_id, @permission)
ON CONFLICT (vfolder_id, user_id) DO UPDATE SET permission = EXCLUDED.permission, updated_at = now()
RETURNING vfolder_id, user_id, permission, created_at, updated_at;

-- name: DeleteMountPolicy :one
DELETE FROM vfolder_user_mount_policies
WHERE vfolder_id = @vfolder_id AND user_id = @user_id
RETURNING vfolder_id, user_id, permission, created_at, updated_at;

-- name: ListMountPolicies :many
SELECT vfolder_id, user_id, permission, created_at, updated_at, count(*) OVER ()::int AS total
FROM vfolder_user_mount_policies
WHERE vfolder_id = @vfolder_id
ORDER BY created_at, user_id
LIMIT @lim OFFSET @off;

-- name: MountContext :many
-- For the vfolders of ids and the user: whether the user owns the personal project of the vfolder, the permission of the mount policy of the user, which is NULL when there is none, and the owner of the vfolder: the email of the user of a personal project (NULL when the user is gone), the name of another project, and the type of the project. The bytes the quota scope of the vfolder used on its storage volume and when they were computed are NULL where there is no volume or no computed usage.
SELECT v.id, COALESCE(p.type = 'personal' AND p.creator_id = @user_id, false)::bool AS personal_owner, mp.permission AS policy,
    u.email AS owner_user_email, gp.name AS owner_project_name, p.type AS owner_project_type,
    qu.used_bytes AS quota_scope_used_bytes, sv.usage_computed_at
FROM vfolders v
JOIN projects p ON p.id = v.project_id
LEFT JOIN users u ON p.type = 'personal' AND u.id = p.creator_id
-- A CASE for the name has no nullable type in sqlc, so a join gives the name of a project that is not personal.
LEFT JOIN projects gp ON gp.id = p.id AND p.type <> 'personal'
LEFT JOIN vfolder_user_mount_policies mp ON mp.vfolder_id = v.id AND mp.user_id = @user_id
LEFT JOIN storage_volumes sv ON sv.id = v.storage_volume_id
LEFT JOIN storage_volume_quota_scope_usages qu ON qu.storage_volume_id = v.storage_volume_id AND qu.quota_scope_id = v.quota_scope_id
WHERE v.id = ANY(@ids::uuid[]);

-- name: ProjectOfVFolder :one
SELECT p.id, p.type, p.state, p.creator_id, p.domain_id
FROM vfolders v
JOIN projects p ON p.id = v.project_id
WHERE v.id = @id;

-- name: MountedByUnfinishedKernel :one
SELECT EXISTS (
    SELECT 1
    FROM kernel_group_vfolder_mounts m
    JOIN kernels k ON k.kernel_group_id = m.kernel_group_id
    WHERE m.vfolder_id = @id AND k.state NOT IN ('terminated', 'cancelled')
)::bool AS mounted;

-- name: IsCloneSource :one
SELECT EXISTS (SELECT 1 FROM vfolders c WHERE c.source_vfolder_id = @id AND c.state = 'creating')::bool AS source;

-- name: UpdateVFolder :one
UPDATE vfolders
SET name = COALESCE(sqlc.narg(name)::text, name),
    cloneable = COALESCE(sqlc.narg(cloneable)::bool, cloneable),
    default_mount_permission = COALESCE(sqlc.narg(default_mount_permission)::text, default_mount_permission),
    updated_at = now()
WHERE id = @id AND state IN ('ready', 'failed')
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: SoftDeleteVFolder :one
UPDATE vfolders
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state IN ('ready', 'failed') AND desired_state IS NULL
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: DeletedFromState :one
-- The state the last soft delete started from, ready when no row names it.
SELECT COALESCE((
    SELECT h.from_state
    FROM transition_history h
    WHERE h.target_id = @id AND h.target_type = 'vfolder' AND h.category = 'state' AND h.to_state = 'deleted' AND h.result <> 'failure'
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
), 'ready')::text AS from_state;

-- name: RestoreVFolder :one
UPDATE vfolders
SET state = @to_state, deleted_at = NULL, updated_at = now()
WHERE vfolders.id = @id AND state = 'deleted' AND desired_state IS NULL
  AND EXISTS (SELECT 1 FROM projects p WHERE p.id = vfolders.project_id AND p.state = 'ready')
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: RequestPurgeVFolder :one
UPDATE vfolders
SET desired_state = 'purged',
    force_requested_at = CASE WHEN @force::bool THEN now() ELSE force_requested_at END,
    updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: ForcePurgeVFolder :one
UPDATE vfolders
SET force_requested_at = now(), updated_at = now()
WHERE id = @id AND desired_state = 'purged' AND force_requested_at IS NULL
RETURNING id, name, project_id, storage_volume_id, unmanaged_path, quota_scope_id, usage_mode, default_mount_permission, cloneable, creator_id, source_vfolder_id, state, COALESCE(desired_state, '')::text AS desired_state, force_requested_at, deleted_at, created_at, updated_at;

-- name: UsedByActiveDeployment :one
SELECT EXISTS (
    SELECT 1
    FROM deployment_revisions r
    JOIN deployments d ON d.id = r.deployment_id
    WHERE d.state <> 'terminated'
      AND (EXISTS (SELECT 1 FROM model_revisions v WHERE v.deployment_revision_id = r.id AND v.model_vfolder_id = @id)
        OR EXISTS (SELECT 1 FROM deployment_revision_mounts m WHERE m.deployment_revision_id = r.id AND m.vfolder_id = @id))
)::bool AS used;

-- name: NamedByModelCard :one
SELECT EXISTS (SELECT 1 FROM model_cards c WHERE c.vfolder_id = @id)::bool AS named;

-- name: DeleteModelCardsOfVFolder :many
DELETE FROM model_cards
WHERE vfolder_id = @id
RETURNING id;

-- name: ProjectsOfScopes :many
-- The projects of the domains, the projects named, and the personal projects of the users.
SELECT p.id
FROM projects p
WHERE p.domain_id = ANY(@domain_ids::uuid[])
    OR p.id = ANY(@project_ids::uuid[])
    OR (p.type = 'personal' AND p.creator_id = ANY(@user_ids::uuid[]))
ORDER BY p.id;

-- name: SharedVFolders :many
-- The vfolders shared with the user and accepted, whose permission cap holds the READ bit (no cap holds every bit).
SELECT sh.target_entity_id
FROM entity_shares sh
WHERE sh.target_entity_type = 'vfolder' AND sh.status = 'accepted'
    AND (sh.permission_cap IS NULL OR (sh.permission_cap::int & @read_bit::int) <> 0)
    AND sh.recipient_entity_type = 'user' AND sh.recipient_entity_id = @user_id;

-- name: GetFileTarget :one
-- The state of a vfolder, the volume and the folder its files are in (an empty relative path: none is stored), and the domain and the storage group the storage policy decides on. A vfolder with no volume, or on a deleted volume, has an empty volume name.
SELECT v.state, COALESCE(v.desired_state, '')::text AS desired_state, v.quota_scope_id, COALESCE(v.relative_path, '')::text AS relative_path, COALESCE(sv.name, '')::text AS volume_name,
    p.domain_id, sv.storage_group_id
FROM vfolders v
JOIN projects p ON p.id = v.project_id
LEFT JOIN storage_volumes sv ON sv.id = v.storage_volume_id AND sv.state <> 'deleted'
WHERE v.id = @id;

-- name: FileVolumeAllows :one
-- Whether a storage policy holds the permission for a file operation of the user, as the host permission of main decides it: the policy of the user, of the domain of the vfolder and of every project of that domain the user is a member of, and the policy of each of them on the storage group of the volume. A project or a domain that is not ready counts for nothing. The policy of the owner of the vfolder is not read.
WITH actor AS (
    SELECT u.id, u.storage_policy_id FROM users u WHERE u.id = @actor_id
), dom AS (
    SELECT d.id, d.storage_policy_id FROM domains d WHERE d.id = @domain_id AND d.state = 'ready'
), member_project AS (
    SELECT p.id, p.storage_policy_id
    FROM actor
    JOIN virtual_entities uv ON uv.entity_type = 'user' AND uv.entity_id = actor.id
    JOIN entity_memberships m ON m.member_entity_id = uv.id
    JOIN virtual_entities pv ON pv.id = m.virtual_entity_id AND pv.entity_type = 'project'
    JOIN projects p ON p.id = pv.entity_id AND p.state = 'ready'
    WHERE p.domain_id = @domain_id
), policy AS (
    SELECT actor.storage_policy_id AS id FROM actor
    UNION SELECT dom.storage_policy_id FROM dom
    UNION SELECT mp.storage_policy_id FROM member_project mp
    UNION SELECT a.storage_policy_id FROM user_storage_group_assignments a JOIN actor ON actor.id = a.user_id WHERE a.storage_group_id = sqlc.narg(group_id)::uuid
    UNION SELECT a.storage_policy_id FROM project_storage_group_assignments a JOIN member_project mp ON mp.id = a.project_id WHERE a.storage_group_id = sqlc.narg(group_id)::uuid
    UNION SELECT a.storage_policy_id FROM domain_storage_group_assignments a JOIN dom ON dom.id = a.domain_id WHERE a.storage_group_id = sqlc.narg(group_id)::uuid
)
SELECT COALESCE(bool_or(@permission::text = ANY(sp.permissions)), false)::bool AS allowed
FROM policy
JOIN storage_policies sp ON sp.id = policy.id;
