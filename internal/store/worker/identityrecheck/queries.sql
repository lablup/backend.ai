-- name: ClaimIdentities :many
-- Takes the identities whose recheck is due and moves their rechecked_at to now, so the next
-- pass does not take them before the interval passes. FOR UPDATE SKIP LOCKED keeps two passes
-- from taking one identity. Only an enabled instance of an enabled kind is rechecked.
WITH due AS (
    SELECT i.id
    FROM user_identities i
    JOIN auth_providers p ON p.id = i.auth_provider_id
    WHERE p.enabled
        AND p.kind = ANY(@kinds::text[])
        AND i.rechecked_at <= now() - make_interval(secs => @interval_seconds::double precision)
        AND NOT EXISTS (SELECT 1 FROM entity_extensions e WHERE e.kind = @extension_kind::text AND e.name = p.kind AND NOT e.enabled)
    ORDER BY i.rechecked_at, i.id
    LIMIT @lim
    FOR UPDATE OF i SKIP LOCKED
)
UPDATE user_identities i
SET rechecked_at = now()
FROM due, auth_providers p
WHERE i.id = due.id AND p.id = i.auth_provider_id
RETURNING i.id, i.user_id, i.auth_provider_id, p.kind, p.slug, p.settings, p.secret, i.issuer, i.subject, i.refresh_token, i.recheck_unavailable_count;

-- name: ConfirmIdentity :exec
UPDATE user_identities
SET recheck_unavailable_count = 0
WHERE id = @id;

-- name: CountUnavailable :one
UPDATE user_identities
SET recheck_unavailable_count = recheck_unavailable_count + 1
WHERE id = @id
RETURNING recheck_unavailable_count;

-- name: ReplaceRefreshToken :execrows
-- Replaces the token only when it is still the one the recheck read.
UPDATE user_identities
SET refresh_token = @new_token, recheck_unavailable_count = 0
WHERE id = @id AND refresh_token IS NOT DISTINCT FROM sqlc.narg(old_token)::text;

-- name: LockUserForRevoke :many
SELECT domain_id
FROM users
WHERE id = @id
FOR SHARE;

-- name: RevokeUserSessions :execrows
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND status = 'active';

-- name: RevokeUserTokens :execrows
UPDATE user_tokens
SET revoked_at = now()
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: InsertRevokedHistory :exec
-- The enum of the result has no value for a revoke by a recheck: revoked_by_admin is the nearest
-- (no user asked for it), and fail_reason tells the cause.
INSERT INTO login_history (user_id, domain_id, result, fail_reason)
SELECT @user_id, @domain_id, 'revoked_by_admin', @reason::text
FROM generate_series(1, @count::int);

-- name: ResetIdentityCount :exec
UPDATE user_identities
SET recheck_unavailable_count = 0
WHERE id = @id;
