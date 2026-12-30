-- A row a request holds is skipped and read again by a later pass, so a deletion does not wait for
-- a code exchange, a cascade or another worker.

-- name: DeleteExpiredCodes :execrows
-- A code that was used has no expiry, so the login with the app cookie stays.
DELETE FROM ingress_access_logins
WHERE id = ANY(ARRAY(
    SELECT l.id FROM ingress_access_logins l
    WHERE l.code_expires_at <= @expired_by
    ORDER BY l.code_expires_at
    LIMIT @lim
    FOR UPDATE SKIP LOCKED
));

-- name: SweepEndedSessionLogins :one
-- Deletes those of the next logins in id order whose login session has ended.
WITH page AS (
    SELECT l.id, l.login_session_id FROM ingress_access_logins l
    WHERE l.id > @after_id
    ORDER BY l.id
    LIMIT @lim
), gone AS (
    DELETE FROM ingress_access_logins
    WHERE id = ANY(ARRAY(
        SELECT l.id FROM ingress_access_logins l
        WHERE l.id IN (
            SELECT p.id FROM page p
            JOIN login_sessions s ON s.id = p.login_session_id
            WHERE s.status <> 'active' OR s.expires_at <= @expired_by OR COALESCE(s.last_accessed_at, s.created_at) <= @idle_before::timestamptz
        )
        FOR UPDATE SKIP LOCKED
    ))
    RETURNING id
)
SELECT (SELECT count(*) FROM page)::int AS read_count,
    (SELECT count(*) FROM gone)::int AS deleted_count,
    COALESCE((SELECT p.id FROM page p ORDER BY p.id DESC LIMIT 1), @after_id)::uuid AS last_id;
