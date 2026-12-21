-- name: Current :many
SELECT s.id, s.state, COALESCE(s.desired_state, '')::text AS desired_state
FROM artifact_registry_scans s
WHERE s.id = ANY(@ids::uuid[]);

-- name: BeginScanCandidates :many
-- The backoff reads the last row of the phase after the last state change of the scan.
SELECT s.id
FROM artifact_registry_scans s
WHERE s.desired_state = 'succeeded' AND s.state = 'pending'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'artifact_registry_scan' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_scan')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: FinishScanCandidates :many
SELECT s.id
FROM artifact_registry_scans s
JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'artifact-scan/' || s.id::text
WHERE s.desired_state = 'succeeded' AND s.state = 'running' AND o.observed_state = 'succeeded'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'artifact_registry_scan' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'finish_scan')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: FailScanCandidates :many
-- A scan fails on a failure observation, or when it has run for longer than the timeout.
SELECT s.id
FROM artifact_registry_scans s
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'artifact-scan/' || s.id::text
WHERE s.desired_state = 'succeeded' AND s.state = 'running'
    AND (o.observed_state = 'failed' OR (o.observed_state IS DISTINCT FROM 'succeeded' AND now() > s.updated_at + sqlc.arg(timeout_seconds)::float8 * interval '1 second'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'artifact_registry_scan' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'fail_scan')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: StartScanCandidates :many
-- The scans that run and have no registration row or no first report. skip holds the scans
-- the Action asked for within the poll interval.
SELECT s.id
FROM artifact_registry_scans s
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'artifact-scan/' || s.id::text
WHERE s.desired_state = 'succeeded' AND s.state = 'running'
    AND o.observed_state IS NULL
    AND s.id <> ALL(@skip::uuid[])
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'artifact_registry_scan' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'start_scan')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: BeginScan :many
UPDATE artifact_registry_scans s
SET state = 'running', updated_at = now()
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'pending' AND s.desired_state = 'succeeded'
RETURNING s.id;

-- name: LockRunningScans :many
-- The running scans of ids with their observation, locked until the end of the transaction.
SELECT s.id, s.artifact_registry_id, s.options, s.credential_id, s.import_requested, s.target_vfolder_requested, s.target_vfolder_id, EXTRACT(EPOCH FROM now() - s.updated_at)::float8 AS age_seconds, o.observed_state, o.observed, o.observed_at
FROM artifact_registry_scans s
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'artifact-scan/' || s.id::text
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'running' AND s.desired_state = 'succeeded'
ORDER BY s.id
FOR UPDATE OF s;

-- name: SettleScan :exec
-- A settled scan lets go of the credential it named and keeps the revision it imported.
UPDATE artifact_registry_scans
SET state = @state::text, desired_state = NULL, credential_id = NULL,
    artifact_revision_id = COALESCE(sqlc.narg(artifact_revision_id)::uuid, artifact_revision_id), updated_at = now()
WHERE id = @id AND state = 'running' AND desired_state = 'succeeded';

-- name: ListScanRequests :many
-- What a scan request to the storage proxy carries.
-- The credential the scan names reads in place of the one of the registry.
SELECT s.id, s.options, r.id AS registry_id, r.type, r.url, r.settings, r.credential_id, s.credential_id AS scan_credential_id
FROM artifact_registry_scans s
JOIN artifact_registries r ON r.id = s.artifact_registry_id
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'running'
ORDER BY s.id;

-- name: InsertArtifact :one
INSERT INTO artifacts (type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, scanned_at)
VALUES (@type, @name, @registry_id, sqlc.narg(source_registry_type), sqlc.narg(source_registry_id), sqlc.narg(description), true, sqlc.narg(extra)::jsonb, 'ready', now())
ON CONFLICT (registry_id, name) DO NOTHING
RETURNING id;

-- name: UpdateScannedArtifact :one
UPDATE artifacts
SET description = sqlc.narg(description), extra = sqlc.narg(extra)::jsonb, scanned_at = now(), updated_at = now()
WHERE registry_id = @registry_id AND name = @name
RETURNING id;

-- name: InsertScannedRevision :one
INSERT INTO artifact_revisions (artifact_id, version, readme, size_bytes, digest, state, remote_state, remote_revision_id, source_created_at, source_updated_at)
VALUES (@artifact_id, @version, sqlc.narg(readme), sqlc.narg(size_bytes), sqlc.narg(digest), 'scanned', sqlc.narg(remote_state), sqlc.narg(remote_revision_id), sqlc.narg(source_created_at), sqlc.narg(source_updated_at))
ON CONFLICT (artifact_id, version) DO NOTHING
RETURNING id;

-- name: GetScannedRevision :one
SELECT id FROM artifact_revisions WHERE artifact_id = @artifact_id AND version = @version;

-- name: UpdateScannedRevision :exec
UPDATE artifact_revisions
SET readme = sqlc.narg(readme),
    remote_state = sqlc.narg(remote_state),
    source_created_at = sqlc.narg(source_created_at),
    source_updated_at = sqlc.narg(source_updated_at),
    size_bytes = CASE WHEN state = 'scanned' THEN sqlc.narg(size_bytes) ELSE size_bytes END,
    digest = CASE WHEN state = 'scanned' THEN sqlc.narg(digest) ELSE digest END,
    updated_at = now()
WHERE artifact_id = @artifact_id AND version = @version;

-- name: LockRevisionToImport :one
-- The revision a scan imports with the state of its artifact, locked until the end of the
-- transaction.
SELECT r.id, r.state, r.desired_state, a.state AS artifact_state
FROM artifact_revisions r
JOIN artifacts a ON a.id = r.artifact_id
WHERE r.id = @id
FOR UPDATE OF r;

-- name: GetDefaultStorageNamespace :one
SELECT n.id
FROM storage_namespaces n
JOIN artifact_storages s ON s.id = n.artifact_storage_id
WHERE s.is_default
ORDER BY n.namespace, n.id
LIMIT 1;

-- name: RequestModelImport :exec
UPDATE artifact_revisions
SET import_id = @import_id::uuid,
    target_vfolder_id = sqlc.narg(target_vfolder_id),
    storage_namespace_id = sqlc.narg(storage_namespace_id),
    storage_prefix = NULL,
    import_credential_id = sqlc.narg(import_credential_id),
    desired_state = 'available',
    state = 'scanned',
    updated_at = now()
WHERE id = @id;
