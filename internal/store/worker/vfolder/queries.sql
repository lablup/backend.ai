-- name: Current :many
SELECT v.id, v.state, COALESCE(v.desired_state, '')::text AS desired_state
FROM vfolders v
WHERE v.id = ANY(@ids::uuid[]);

-- name: CreateFolderCandidates :many
-- A creating vfolder whose folder operation has no first report: the request is made again until the Storage Proxy reports.
SELECT v.id
FROM vfolders v
WHERE v.state = 'creating' AND v.source_vfolder_id IS NULL
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_folder:' || v.id::text AND o.observed_state IS NOT NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'create_folder')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: CloneFolderCandidates :many
-- A creating vfolder with a source whose clone operation has no first report.
SELECT v.id
FROM vfolders v
WHERE v.state = 'creating' AND v.source_vfolder_id IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'clone_folder:' || v.id::text AND o.observed_state IS NOT NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'clone_folder')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: PurgeFolderCandidates :many
-- A purging vfolder on a volume whose delete operation is not running or done, and that no clone in progress copies, no user directory in creation is made in, and that no kernel or replica without a session mounts unless the purge is forced.
SELECT v.id
FROM vfolders v
WHERE v.state = 'purging' AND v.unmanaged_path IS NULL
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'purge_folder:' || v.id::text AND o.observed_state IN ('running', 'succeeded'))
    AND NOT EXISTS (SELECT 1 FROM vfolders c WHERE c.source_vfolder_id = v.id AND c.state = 'creating')
    AND NOT EXISTS (SELECT 1 FROM vfolder_user_directories d WHERE d.vfolder_id = v.id AND d.state = 'creating')
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM kernel_group_vfolder_mounts m
            JOIN kernels k ON k.kernel_group_id = m.kernel_group_id
            WHERE m.vfolder_id = v.id AND k.state NOT IN ('terminated', 'cancelled')))
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM deployment_revision_mounts m
            JOIN replicas r ON r.revision_id = m.deployment_revision_id
            WHERE m.vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM model_revisions mr
            JOIN replicas r ON r.revision_id = mr.deployment_revision_id
            WHERE mr.model_vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge_folder')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: FinishCreateCandidates :many
-- A creating vfolder whose folder operation reported succeeded.
SELECT v.id
FROM vfolders v
WHERE v.state = 'creating' AND v.desired_state IS NULL
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = CASE WHEN v.source_vfolder_id IS NULL THEN 'create_folder:' ELSE 'clone_folder:' END || v.id::text AND o.observed_state = 'succeeded')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_create')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: FailCreateCandidates :many
-- A creating vfolder whose folder operation reported failed.
SELECT v.id
FROM vfolders v
WHERE v.state = 'creating' AND v.desired_state IS NULL
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = CASE WHEN v.source_vfolder_id IS NULL THEN 'create_folder:' ELSE 'clone_folder:' END || v.id::text AND o.observed_state = 'failed')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'fail_create')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: BeginPurgeCandidates :many
-- A vfolder in the state of from_state whose purge is requested.
SELECT v.id
FROM vfolders v
WHERE v.desired_state = 'purged' AND v.state = @from_state::text
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: PurgeCandidates :many
-- A purging vfolder whose delete operation succeeded (an unmanaged one needs none), that no clone in progress copies, that has no unfinished user directory operation and that no kernel or replica without a session mounts unless the purge is forced.
SELECT v.id
FROM vfolders v
WHERE v.desired_state = 'purged' AND v.state = 'purging'
    AND (v.unmanaged_path IS NOT NULL OR EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'purge_folder:' || v.id::text AND o.observed_state = 'succeeded'))
    AND NOT EXISTS (SELECT 1 FROM vfolders c WHERE c.source_vfolder_id = v.id AND c.state = 'creating')
    AND NOT EXISTS (SELECT 1 FROM vfolder_user_directories d WHERE d.vfolder_id = v.id AND d.state = 'creating')
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM kernel_group_vfolder_mounts m
            JOIN kernels k ON k.kernel_group_id = m.kernel_group_id
            WHERE m.vfolder_id = v.id AND k.state NOT IN ('terminated', 'cancelled')))
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM deployment_revision_mounts m
            JOIN replicas r ON r.revision_id = m.deployment_revision_id
            WHERE m.vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
    AND (v.force_requested_at IS NOT NULL OR NOT EXISTS (
            SELECT 1 FROM model_revisions mr
            JOIN replicas r ON r.revision_id = mr.deployment_revision_id
            WHERE mr.model_vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = v.id AND h.target_type = 'vfolder' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = v.state AND l.to_state = v.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY v.id
LIMIT @lim;

-- name: FinishCreate :many
UPDATE vfolders v
SET state = 'ready', updated_at = now()
WHERE v.id = ANY(@ids::uuid[]) AND v.state = 'creating' AND v.desired_state IS NULL
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = CASE WHEN v.source_vfolder_id IS NULL THEN 'create_folder:' ELSE 'clone_folder:' END || v.id::text AND o.observed_state = 'succeeded')
RETURNING v.id;

-- name: FailCreate :many
UPDATE vfolders v
SET state = 'failed', updated_at = now()
FROM runtime_objects o
WHERE v.id = ANY(@ids::uuid[]) AND v.state = 'creating' AND v.desired_state IS NULL
    AND o.external_kind = 'storage_operation' AND o.external_id = CASE WHEN v.source_vfolder_id IS NULL THEN 'create_folder:' ELSE 'clone_folder:' END || v.id::text AND o.observed_state = 'failed'
RETURNING v.id, o.observed;

-- name: BeginPurge :many
UPDATE vfolders v
SET state = 'purging', deleted_at = COALESCE(v.deleted_at, now()), updated_at = now()
WHERE v.id = ANY(@ids::uuid[]) AND v.state = @from_state::text AND v.desired_state = 'purged'
RETURNING v.id;

-- name: LockPurging :many
SELECT v.id
FROM vfolders v
WHERE v.id = ANY(@ids::uuid[]) AND v.state = 'purging' AND v.desired_state = 'purged'
ORDER BY v.id
FOR UPDATE;

-- name: Blocked :many
-- The locked vfolders that wait: a clone in progress copies one, a user directory operation is unfinished, a kernel or a replica without a session mounts one (unless the purge is forced), or the delete operation has not succeeded.
SELECT v.id
FROM vfolders v
WHERE v.id = ANY(@ids::uuid[])
    AND (
        (v.unmanaged_path IS NULL AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'purge_folder:' || v.id::text AND o.observed_state = 'succeeded'))
        OR EXISTS (SELECT 1 FROM vfolders c WHERE c.source_vfolder_id = v.id AND c.state = 'creating')
        OR EXISTS (SELECT 1 FROM vfolder_user_directories d WHERE d.vfolder_id = v.id AND d.state = 'creating')
        OR (v.force_requested_at IS NULL AND EXISTS (
            SELECT 1 FROM kernel_group_vfolder_mounts m
            JOIN kernels k ON k.kernel_group_id = m.kernel_group_id
            WHERE m.vfolder_id = v.id AND k.state NOT IN ('terminated', 'cancelled')))
        OR (v.force_requested_at IS NULL AND EXISTS (
            SELECT 1 FROM deployment_revision_mounts m
            JOIN replicas r ON r.revision_id = m.deployment_revision_id
            WHERE m.vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
        OR (v.force_requested_at IS NULL AND EXISTS (
            SELECT 1 FROM model_revisions mr
            JOIN replicas r ON r.revision_id = mr.deployment_revision_id
            WHERE mr.model_vfolder_id = v.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'))
    );

-- name: WithModelCard :many
SELECT DISTINCT c.vfolder_id
FROM model_cards c
WHERE c.vfolder_id = ANY(@ids::uuid[]);

-- name: DeleteVFolderAutoMounts :many
DELETE FROM vfolder_auto_mounts
WHERE vfolder_id = @vfolder_id
RETURNING id;

-- name: DeleteVFolder :execrows
DELETE FROM vfolders
WHERE id = @id AND state = 'purging';

-- name: LoadOperations :many
-- The folder of each vfolder of ids, whether its create or clone succeeded (or failed with relative_path_missing: the folder exists) and left no relative path, the folder of its source, and the limit of the quota scope of the owner (the policy of the user of a personal project, else of the project).
SELECT v.id, v.quota_scope_id, v.storage_volume_id, sv.name AS volume_name, v.relative_path,
    v.source_vfolder_id, src.quota_scope_id AS source_quota_scope_id, src.storage_volume_id AS source_storage_volume_id, ssv.name AS source_volume_name, src.relative_path AS source_relative_path,
    COALESCE((
        SELECT sp.max_quota_scope_size
        FROM storage_policies sp
        WHERE sp.id = CASE WHEN p.type = 'personal'
            THEN (SELECT u.storage_policy_id FROM users u WHERE u.id = p.creator_id)
            ELSE p.storage_policy_id END
    ), 0)::bigint AS max_quota_scope_size,
    (v.relative_path IS NULL AND EXISTS (
        SELECT 1 FROM runtime_objects o
        WHERE o.external_kind = 'storage_operation'
            AND o.external_id IN ('create_folder:' || v.id::text, 'clone_folder:' || v.id::text)
            AND (o.observed_state = 'succeeded' OR (o.observed_state = 'failed' AND o.observed ->> 'code' = 'relative_path_missing'))
    )) AS path_missing
FROM vfolders v
JOIN projects p ON p.id = v.project_id
LEFT JOIN storage_volumes sv ON sv.id = v.storage_volume_id
LEFT JOIN vfolders src ON src.id = v.source_vfolder_id
LEFT JOIN storage_volumes ssv ON ssv.id = src.storage_volume_id
WHERE v.id = ANY(@ids::uuid[]);

-- name: RunningCandidates :many
-- A vfolder in the state whose storage operation reported running: its report is asked again.
SELECT v.id
FROM vfolders v
WHERE v.state = @state::text
    AND EXISTS (
        SELECT 1 FROM runtime_objects o
        WHERE o.external_kind = 'storage_operation' AND o.observed_state = 'running'
            AND o.external_id IN ('create_folder:' || v.id::text, 'clone_folder:' || v.id::text, 'purge_folder:' || v.id::text))
ORDER BY v.id
LIMIT @lim;

-- name: RecordRelativePath :execrows
-- The path the Storage Proxy reported for the folder of a creating vfolder. A recorded path stays.
UPDATE vfolders
SET relative_path = @relative_path::text, updated_at = now()
WHERE id = @id AND state = 'creating' AND relative_path IS NULL;

-- name: UserDirectoryCurrent :many
SELECT d.id, d.state
FROM vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[]);

-- name: CreateUserDirectoryCandidates :many
-- A creating user directory whose operation has no first report, in a ready vfolder or with the operation registered: the request is made again until the Storage Proxy reports.
SELECT d.id
FROM vfolder_user_directories d
JOIN vfolders v ON v.id = d.vfolder_id
WHERE d.state = 'creating'
    AND (v.state = 'ready' OR EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text))
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text AND o.observed_state IS NOT NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'user_directory' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'create_user_directory')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: RunningUserDirectoryCandidates :many
-- A creating user directory whose operation reported running: its report is asked again.
SELECT d.id
FROM vfolder_user_directories d
WHERE d.state = 'creating'
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text AND o.observed_state = 'running')
ORDER BY d.id
LIMIT @lim;

-- name: FinishUserDirectoryCandidates :many
-- A creating user directory whose operation reported succeeded.
SELECT d.id
FROM vfolder_user_directories d
WHERE d.state = 'creating'
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text AND o.observed_state = 'succeeded')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'user_directory' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: FailUserDirectoryCandidates :many
-- A creating user directory whose operation reported failed, or whose vfolder failed or is being purged and whose operation is not registered: no request is made. A deleted vfolder can be restored, so its row waits.
SELECT d.id
FROM vfolder_user_directories d
JOIN vfolders v ON v.id = d.vfolder_id
WHERE d.state = 'creating'
    AND (
        EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text AND o.observed_state = 'failed')
        OR (v.state IN ('failed', 'purging') AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text)))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'user_directory' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'fail')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: FinishUserDirectories :many
UPDATE vfolder_user_directories d
SET state = 'ready', failure_code = NULL, updated_at = now()
WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'creating'
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text AND o.observed_state = 'succeeded')
RETURNING d.id;

-- name: FailUserDirectories :many
-- The code of the report is the failure code of the row, and vfolder_failed when the vfolder cannot take the directory. The caller locks the rows first (LockCreatingUserDirectories), so a registration in progress is seen and two overlapping fails move a row once; the update applies only to a row still creating.
WITH r AS (
    SELECT d.id, o.observed_state, o.observed
    FROM vfolder_user_directories d
    JOIN vfolders v ON v.id = d.vfolder_id
    LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text
    WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'creating'
        AND (o.observed_state = 'failed' OR (v.state IN ('failed', 'purging') AND o.id IS NULL))
    FOR UPDATE OF d
)
UPDATE vfolder_user_directories d
SET state = 'failed',
    failure_code = CASE WHEN r.observed_state = 'failed' THEN NULLIF(left(COALESCE(r.observed ->> 'code', ''), 64), '') ELSE @vfolder_failed::text END,
    updated_at = now()
FROM r
WHERE d.id = r.id AND d.state = 'creating'
RETURNING d.id, (CASE WHEN r.observed_state = 'failed' THEN r.observed ELSE jsonb_build_object('code', @vfolder_failed::text, 'message', 'the vfolder is not available for the directory') END)::jsonb AS observed;

-- name: LoadUserDirectories :many
-- The folder of the vfolder of each user directory of ids and the uid of what mounts it. The uid is that of the first of: a current kernel of an unfinished session of the user; the revision of a group of a live deployment of the user, which a replica group runs without a session (the target group before the primary one, in it the complete target revision, else the current one; of several deployments the newest revision); a current kernel of a finished session; the container uid of the user. A session is the newest one. -1 is no uid.
SELECT d.id, d.user_id, d.vfolder_id, v.quota_scope_id, sv.name AS volume_name, v.relative_path,
    COALESCE(CASE WHEN k.id IS NOT NULL AND NOT k.finished THEN k.uid WHEN r.id IS NOT NULL THEN r.container_uid
        WHEN k.id IS NOT NULL THEN k.uid ELSE u.container_uid END, -1)::integer AS uid
FROM vfolder_user_directories d
JOIN vfolders v ON v.id = d.vfolder_id
JOIN users u ON u.id = d.user_id
LEFT JOIN storage_volumes sv ON sv.id = v.storage_volume_id
LEFT JOIN LATERAL (
    SELECT k.id, k.uid, (s.state IN ('terminated', 'cancelled'))::boolean AS finished
    FROM sessions s
    JOIN kernels k ON k.session_id = s.id AND k.is_current
    JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = k.kernel_group_id AND m.vfolder_id = d.vfolder_id
    WHERE s.user_id = d.user_id
    ORDER BY (s.state IN ('terminated', 'cancelled')), s.created_at DESC, s.id DESC, k.id
    LIMIT 1
) k ON true
LEFT JOIN LATERAL (
    SELECT c.id, c.container_uid
    FROM (
        SELECT DISTINCT ON (p.id) rv.id, rv.container_uid, rv.created_at
        FROM deployments p
        JOIN replica_groups g ON g.deployment_id = p.id AND (g.id = p.primary_replica_group_id OR g.id = p.target_replica_group_id)
        JOIN deployment_revisions rv ON (rv.id = g.target_revision_id OR rv.id = g.current_revision_id) AND rv.content_complete
        JOIN deployment_revision_mounts rm ON rm.deployment_revision_id = rv.id AND rm.vfolder_id = d.vfolder_id
        WHERE p.owner_id = d.user_id AND p.state <> 'terminated'
        ORDER BY p.id, (g.id IS NOT DISTINCT FROM p.target_replica_group_id) DESC, (rv.id IS NOT DISTINCT FROM g.target_revision_id) DESC
    ) c
    ORDER BY c.created_at DESC, c.id DESC
    LIMIT 1
) r ON true
WHERE d.id = ANY(@ids::uuid[]);

-- name: ShareCreatingUserDirectories :many
-- Locks the creating user directories of ids against a fail, which locks them for update: a row the fail moved first is not returned, and a fail waits for the registration of the operation.
SELECT d.id
FROM vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'creating'
ORDER BY d.id
FOR SHARE;

-- name: LockCreatingUserDirectories :many
-- Locks the creating user directories of ids for update, in id order, before a fail looks at their operations.
SELECT d.id
FROM vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'creating'
ORDER BY d.id
FOR UPDATE;

-- name: UserDirectoryIDs :many
-- The user directories of the vfolders of ids.
SELECT d.id
FROM vfolder_user_directories d
WHERE d.vfolder_id = ANY(@ids::uuid[]);
