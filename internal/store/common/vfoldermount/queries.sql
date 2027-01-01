-- name: ListMountRows :many
-- For the vfolders of ids and the user: whether the user owns the personal project of the vfolder, the permission of the mount policy of the user, which is NULL when there is none, the default mount permission, and the domain and the storage group that the storage policy check takes. The group is NULL for a vfolder with no volume or on a deleted one.
SELECT v.id, COALESCE(p.type = 'personal' AND p.creator_id = @user_id, false)::bool AS personal_owner, mp.permission AS policy,
    v.default_mount_permission, p.domain_id, sv.storage_group_id
FROM vfolders v
JOIN projects p ON p.id = v.project_id
LEFT JOIN vfolder_user_mount_policies mp ON mp.vfolder_id = v.id AND mp.user_id = @user_id
LEFT JOIN storage_volumes sv ON sv.id = v.storage_volume_id AND sv.state <> 'deleted'
WHERE v.id = ANY(@ids::uuid[]);

-- name: VolumeAllows :one
-- Whether a storage policy holds the permission for an operation of the user on a volume, as the host permission of main decides it: the policy of the user, of the domain of the vfolder and of every project of that domain the user is a member of, and the policy of each of them on the storage group of the volume. A project or a domain that is not ready counts for nothing. The policy of the owner of the vfolder is not read.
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
