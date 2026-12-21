-- name: Current :many
SELECT r.id, r.state, COALESCE(r.desired_state, '')::text AS desired_state
FROM artifact_revisions r
WHERE r.id = ANY(@ids::uuid[]);

-- name: Candidates :many
-- The revisions in from_state with the request desired_state that meet the condition of the
-- transition: the artifact is ready (needs_ready) and the storage operation named by
-- object_suffix, the import or the cleanup, has one of the observed states (none needs no
-- observation). The backoff reads the last row of the phase after the last state change of
-- the revision.
SELECT r.id
FROM artifact_revisions r
WHERE r.state = @from_state::text AND r.desired_state = @desired_state::text
    AND (NOT @needs_ready::boolean OR EXISTS (SELECT 1 FROM artifacts a WHERE a.id = r.artifact_id AND a.state = 'ready'))
    AND (cardinality(@observed::text[]) = 0 OR EXISTS (
        SELECT 1 FROM runtime_objects o
        WHERE o.external_kind = 'storage_operation' AND o.external_id = r.import_id::text || @object_suffix::text
            AND o.observed_state = ANY(@observed::text[])))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'artifact_revision' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: StartCandidates :many
-- The revisions in state with a request that have no registration row or no first report of
-- the storage operation named by object_suffix. skip holds the revisions the Action asked
-- for within the poll interval.
SELECT r.id
FROM artifact_revisions r
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = r.import_id::text || @object_suffix::text
WHERE r.state = @state::text AND r.desired_state = @desired_state::text AND r.import_id IS NOT NULL
    AND o.observed_state IS NULL
    AND r.id <> ALL(@skip::uuid[])
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'artifact_revision' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase::text)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: LockForApply :many
-- The revisions of ids in from_state with the request desired_state, with the observation of
-- the storage operation named by object_suffix, locked until the end of the transaction.
SELECT r.id, r.import_id, (a.state = 'ready')::boolean AS artifact_ready, o.observed_state, o.observed
FROM artifact_revisions r
JOIN artifacts a ON a.id = r.artifact_id
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = r.import_id::text || @object_suffix::text
WHERE r.id = ANY(@ids::uuid[]) AND r.state = @from_state::text AND r.desired_state = @desired_state::text
ORDER BY r.id
FOR UPDATE OF r;

-- name: MoveRevision :exec
-- Clearing the request (a failed import) lets go of the credential the import named.
UPDATE artifact_revisions
SET state = @to_state::text,
    desired_state = CASE WHEN @clear_desired::boolean THEN NULL ELSE desired_state END,
    import_credential_id = CASE WHEN @clear_desired::boolean THEN NULL ELSE import_credential_id END,
    updated_at = now()
WHERE id = @id;

-- name: FinishImport :exec
UPDATE artifact_revisions
SET state = @to_state::text,
    desired_state = NULL,
    import_credential_id = NULL,
    digest = COALESCE(sqlc.narg(digest), digest),
    size_bytes = COALESCE(sqlc.narg(size_bytes), size_bytes),
    verification_result = sqlc.narg(verification_result)::jsonb,
    updated_at = now()
WHERE id = @id;

-- name: FinishCleanup :exec
UPDATE artifact_revisions
SET state = 'scanned',
    desired_state = NULL,
    import_id = NULL,
    target_vfolder_id = NULL,
    storage_prefix = NULL,
    storage_namespace_id = NULL,
    import_credential_id = NULL,
    updated_at = now()
WHERE id = @id;

-- name: SetImportID :exec
-- Gives a revision that has none the id of the storage operation of its cleanup.
UPDATE artifact_revisions SET import_id = @import_id WHERE id = @id AND import_id IS NULL;

-- name: ListRequests :many
-- What an import or a cleanup request to the storage proxy carries, for the revisions in state
-- with the request desired_state.
SELECT r.id, r.import_id, r.version, r.remote_revision_id, r.target_vfolder_id, r.storage_prefix, r.storage_namespace_id,
    a.name AS artifact_name, a.type AS artifact_type,
    g.type AS registry_type, g.url AS registry_url, g.settings AS registry_settings, g.credential_id AS registry_credential_id, r.import_credential_id
FROM artifact_revisions r
JOIN artifacts a ON a.id = r.artifact_id
JOIN artifact_registries g ON g.id = a.registry_id
WHERE r.id = ANY(@ids::uuid[]) AND r.import_id IS NOT NULL
    AND r.state = @state::text AND r.desired_state = @desired_state::text
ORDER BY r.id;

