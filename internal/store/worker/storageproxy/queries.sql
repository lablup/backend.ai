-- name: WorkerKeys :many
-- The worker keys of a Storage Proxy, one row per version, in the stored encrypted form.
SELECT k.version, k.encrypted_key
FROM storage_proxy_worker_keys k
WHERE k.storage_proxy_id = @storage_proxy_id
ORDER BY k.version;

-- name: InsertWorkerKey :execrows
-- A version that exists stays as it is.
INSERT INTO storage_proxy_worker_keys (storage_proxy_id, version, encrypted_key)
VALUES (@storage_proxy_id, @version, @encrypted_key)
ON CONFLICT (storage_proxy_id, version) DO NOTHING;

-- name: WorkerKeyVersions :many
-- The versions of the worker keys, with no key: all of them, or the ones of a Storage Proxy.
SELECT k.storage_proxy_id, k.version, k.created_at
FROM storage_proxy_worker_keys k
WHERE (sqlc.narg(storage_proxy_id)::uuid IS NULL OR k.storage_proxy_id = sqlc.narg(storage_proxy_id)::uuid)
ORDER BY k.storage_proxy_id, k.version;

-- name: Attempts :many
-- The attempt state of the operations of a kind, by the external id of their runtime objects.
SELECT o.external_id, a.attempt, a.expires_at, a.dead, a.unconfirmed, a.failures, a.next_at
FROM storage_proxy_attempts a
JOIN runtime_objects o ON o.id = a.runtime_object_id
WHERE o.external_kind = @external_kind
  AND o.external_id = ANY(@external_ids::text[]);

-- name: StartAttempt :execrows
-- Writes the first state of an attempt: it is written when the operation has no row or its row is
-- of an older attempt (N when this is N+1), so of two writers of one attempt only one wins. No row
-- is written when the operation has no runtime object.
INSERT INTO storage_proxy_attempts (runtime_object_id, attempt, expires_at, dead, unconfirmed, failures, next_at)
SELECT o.id, @attempt, @expires_at, @dead, @unconfirmed, @failures, sqlc.narg(next_at)
FROM runtime_objects o
WHERE o.external_kind = @external_kind AND o.external_id = @external_id
ON CONFLICT (runtime_object_id) DO UPDATE
SET attempt = EXCLUDED.attempt, expires_at = EXCLUDED.expires_at, dead = EXCLUDED.dead,
    unconfirmed = EXCLUDED.unconfirmed, failures = EXCLUDED.failures, next_at = EXCLUDED.next_at,
    updated_at = now()
WHERE storage_proxy_attempts.attempt < EXCLUDED.attempt;

-- name: SaveAttempt :execrows
-- Updates the state of the attempt the row holds. The expiry, which the request was signed with,
-- never changes, a dead mark is never cleared, and the failures and the next time never go down, so
-- an update made from an older read cannot undo a newer one. A row of another attempt is not touched.
UPDATE storage_proxy_attempts a
SET dead = a.dead OR @dead::boolean, unconfirmed = a.unconfirmed AND @unconfirmed::boolean,
    failures = GREATEST(a.failures, @failures::integer), next_at = GREATEST(a.next_at, sqlc.narg(next_at)::timestamptz),
    updated_at = now()
FROM runtime_objects o
WHERE a.runtime_object_id = o.id
  AND o.external_kind = @external_kind AND o.external_id = @external_id
  AND a.attempt = @attempt;

-- name: ConfirmAttempt :execrows
-- Marks the attempt answered by the Storage Proxy. A dead attempt is left as it is, so a confirmation
-- made from an older read does not undo the dead mark.
UPDATE storage_proxy_attempts a
SET unconfirmed = false, updated_at = now()
FROM runtime_objects o
WHERE a.runtime_object_id = o.id
  AND o.external_kind = @external_kind AND o.external_id = @external_id
  AND a.attempt = @attempt AND NOT a.dead;
