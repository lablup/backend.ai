-- name: AcquireLease :one
-- Takes the lease when it has no row or its row expired, and raises term. A lease another
-- holder has, or this holder has and that has not expired, returns no row.
INSERT INTO leases (name, holder, term, expires_at)
VALUES (@name, @holder, 1, now() + make_interval(secs => @ttl_seconds::double precision))
ON CONFLICT (name) DO UPDATE
SET holder = EXCLUDED.holder, term = leases.term + 1, expires_at = EXCLUDED.expires_at
WHERE leases.expires_at <= now()
RETURNING term;

-- name: RenewLease :execrows
UPDATE leases
SET expires_at = now() + make_interval(secs => @ttl_seconds::double precision)
WHERE name = @name AND holder = @holder AND term = @term;

-- name: ReleaseLease :exec
UPDATE leases
SET expires_at = now()
WHERE name = @name AND holder = @holder AND term = @term;

-- name: DeleteRemovedEnvironmentLeases :execrows
-- The expired leases of the execution environments that no longer exist. The name of a lease with
-- the prefix ends with the id of the environment, which the primary key of the environments serves.
-- leases has one row per lease, and a prefix match on the name cannot use the primary key: delete
-- the mark when the leases of environments have a column of their own to match on.
/* @sqlc-vet-disable */
DELETE FROM leases l
WHERE starts_with(l.name, @prefix::text)
    AND l.expires_at <= now()
    AND NOT EXISTS (SELECT 1 FROM execution_environments e WHERE e.id = CASE WHEN starts_with(l.name, @prefix::text) THEN substr(l.name, length(@prefix::text) + 1)::uuid END);

-- name: IsLeaseHeld :one
-- Whether the holder has the lease and it has not expired.
SELECT EXISTS (
    SELECT 1 FROM leases WHERE name = @name AND holder = @holder AND expires_at > now()
)::boolean AS held;
