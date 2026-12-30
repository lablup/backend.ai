-- name: Current :many
SELECT s.id, s.state, COALESCE(s.desired_state, '')::text AS desired_state
FROM container_registry_namespace_scans s
WHERE s.id = ANY(@ids::uuid[]);

-- name: BeginScanCandidates :many
-- A pending scan waits while its namespace or its server is not ready.
SELECT s.id
FROM container_registry_namespace_scans s
JOIN container_registry_namespaces n ON n.id = s.namespace_id
JOIN container_registries r ON r.id = n.registry_id
WHERE s.state = 'pending' AND s.desired_state = 'succeeded'
    AND n.state = 'ready' AND n.desired_state IS NULL
    AND r.state = 'ready' AND r.desired_state IS NULL
ORDER BY s.id
LIMIT @lim;

-- name: BeginScan :many
UPDATE container_registry_namespace_scans s
SET state = 'running', updated_at = now()
FROM container_registry_namespaces n, container_registries r
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'pending' AND s.desired_state = 'succeeded'
    AND n.id = s.namespace_id AND n.state = 'ready' AND n.desired_state IS NULL
    AND r.id = n.registry_id AND r.state = 'ready' AND r.desired_state IS NULL
RETURNING s.id;

-- name: FinishScanCandidates :many
-- The last page was read: the cursor is the empty string.
SELECT s.id
FROM container_registry_namespace_scans s
WHERE s.state = 'running' AND s.desired_state = 'succeeded' AND s.cursor = ''
ORDER BY s.id
LIMIT @lim;

-- name: FinishScan :many
UPDATE container_registry_namespace_scans s
SET state = 'succeeded', desired_state = NULL, updated_at = now()
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'running' AND s.desired_state = 'succeeded' AND s.cursor = ''
RETURNING s.id;

-- name: FailScanCandidates :many
-- A running scan that has pages left and past its deadline, or whose last scan_page row is a
-- failure with a code that no retry helps.
SELECT s.id
FROM container_registry_namespace_scans s
WHERE s.state = 'running' AND s.desired_state = 'succeeded' AND s.cursor IS DISTINCT FROM ''
    AND (
        COALESCE((SELECT max(h.created_at) FROM transition_history h WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state' AND h.created_at >= s.created_at AND h.from_state = 'pending' AND h.to_state = 'running'), s.created_at) + sqlc.arg(deadline_seconds)::float8 * interval '1 second' < now()
        OR EXISTS (
            SELECT 1
            FROM (
                SELECT h.result, h.error_code
                FROM transition_history h
                WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state'
                    AND COALESCE(h.phase, '') = 'scan_page'
                ORDER BY h.created_at DESC, h.id DESC
                LIMIT 1
            ) l
            WHERE l.result = 'failure' AND l.error_code = ANY(@stop_codes::text[])
        )
    )
ORDER BY s.id
LIMIT @lim;

-- name: LockRunningScans :many
-- It locks the running scans that have pages left and returns the last scan_page failure of
-- each, for FailScan to decide on.
SELECT s.id, COALESCE((SELECT max(h.created_at) FROM transition_history h WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state' AND h.created_at >= s.created_at AND h.from_state = 'pending' AND h.to_state = 'running'), s.created_at) AS started_at,
    COALESCE((
        SELECT h.error_code
        FROM transition_history h
        WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state'
            AND COALESCE(h.phase, '') = 'scan_page' AND h.result = 'failure'
        ORDER BY h.created_at DESC, h.id DESC
        LIMIT 1
    ), '')::text AS last_code,
    COALESCE((
        SELECT h.message
        FROM transition_history h
        WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state'
            AND COALESCE(h.phase, '') = 'scan_page' AND h.result = 'failure'
        ORDER BY h.created_at DESC, h.id DESC
        LIMIT 1
    ), '')::text AS last_message
FROM container_registry_namespace_scans s
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'running' AND s.desired_state = 'succeeded' AND s.cursor IS DISTINCT FROM ''
FOR UPDATE OF s;

-- name: MarkScansFailed :many
UPDATE container_registry_namespace_scans
SET state = 'failed', desired_state = NULL, updated_at = now()
WHERE id = ANY(@ids::uuid[]) AND state = 'running' AND desired_state = 'succeeded'
RETURNING id;

-- name: ScanPageCandidates :many
-- A running scan with pages left whose namespace is ready, that has no stop and is not past its
-- deadline, counted from the move to running, and whose last
-- scan_page failure is not within the backoff.
SELECT s.id
FROM container_registry_namespace_scans s
JOIN container_registry_namespaces n ON n.id = s.namespace_id
JOIN container_registries r ON r.id = n.registry_id
WHERE s.state = 'running' AND s.desired_state = 'succeeded' AND s.cursor IS DISTINCT FROM ''
    AND n.state = 'ready' AND n.desired_state IS NULL
    AND r.state = 'ready' AND r.desired_state IS NULL
    AND COALESCE((SELECT max(h.created_at) FROM transition_history h WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state' AND h.created_at >= s.created_at AND h.from_state = 'pending' AND h.to_state = 'running'), s.created_at) + sqlc.arg(deadline_seconds)::float8 * interval '1 second' >= now()
    AND NOT (s.id = ANY(@skip::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.error_code, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'scan_page')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND (
                l.error_code = ANY(@stop_codes::text[])
                OR l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
            )
    )
ORDER BY s.id
LIMIT @lim;

-- name: ScanTargets :many
SELECT s.id, s.namespace_id, s.reference, s.cursor, n.namespace, n.settings AS namespace_settings,
    r.registry_name, r.type, r.url, r.ssl_verify, r.settings AS server_settings
FROM container_registry_namespace_scans s
JOIN container_registry_namespaces n ON n.id = s.namespace_id
JOIN container_registries r ON r.id = n.registry_id
WHERE s.id = ANY(@ids::uuid[]) AND s.state = 'running' AND s.desired_state = 'succeeded';

-- name: NamespaceCredentials :many
-- The login of each namespace: a credential that serves its server and reaches the namespace
-- first, else the oldest one that serves the server. A credential whose purge is requested or
-- under way is not used.
SELECT DISTINCT ON (n.id) n.id AS namespace_id, c.type, c.settings, c.secret
FROM container_registry_namespaces n
JOIN container_registry_credentials rc ON rc.registry_id = n.registry_id
JOIN credentials c ON c.id = rc.credential_id AND c.state = 'ready' AND c.desired_state IS NULL
LEFT JOIN container_registry_credential_namespaces cn ON cn.credential_id = c.id AND cn.namespace_id = n.id
WHERE n.id = ANY(@namespace_ids::uuid[])
ORDER BY n.id, (cn.credential_id IS NULL), c.created_at, c.id;

-- name: LockRunningScan :one
-- The scan and its namespace are locked for the write of a page. A purging namespace gets no
-- new image.
SELECT s.id
FROM container_registry_namespace_scans s
JOIN container_registry_namespaces n ON n.id = s.namespace_id
JOIN container_registries r ON r.id = n.registry_id
WHERE s.id = @id AND s.state = 'running' AND s.desired_state = 'succeeded'
    AND s.cursor IS NOT DISTINCT FROM sqlc.narg(expected_cursor)::text
    AND n.state = 'ready' AND n.desired_state IS NULL
    AND r.state = 'ready' AND r.desired_state IS NULL
FOR UPDATE OF s
FOR SHARE OF n;

-- name: UpsertImage :one
-- An image with the same identity in another namespace is left as it is and returns no row.
INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels, entrypoint, cmd)
VALUES (@name, @registry, @project, @image, @tag, @namespace_id, @architecture, left(@config_digest::text, 72), @size_bytes, 'COMPUTE', @labels::json, @entrypoint, @cmd)
ON CONFLICT (registry, project, name, tag, architecture) DO UPDATE
SET config_digest = EXCLUDED.config_digest, size_bytes = EXCLUDED.size_bytes, labels = EXCLUDED.labels,
    entrypoint = EXCLUDED.entrypoint, cmd = EXCLUDED.cmd, updated_at = now()
WHERE images.namespace_id = EXCLUDED.namespace_id AND images.desired_state IS NULL
RETURNING id;

-- name: AdvanceScan :one
UPDATE container_registry_namespace_scans
SET cursor = @cursor::text,
    scanned_count = scanned_count + @scanned::int,
    skipped_count = skipped_count + @skipped::int,
    failed_count = failed_count + @failed::int,
    updated_at = now()
WHERE id = @id AND cursor IS NOT DISTINCT FROM sqlc.narg(expected_cursor)::text
RETURNING id;

-- name: LastScanPageFailed :one
SELECT COALESCE((
    SELECT h.result = 'failure'
    FROM transition_history h
    WHERE h.target_id = @id AND h.target_type = sqlc.arg(target_type)::text AND h.category = 'state'
        AND COALESCE(h.phase, '') = 'scan_page'
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
), false)::boolean AS failed;
